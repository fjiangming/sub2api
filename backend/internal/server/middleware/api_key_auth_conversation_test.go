//go:build unit

package middleware

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/conversationlog"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// The collector initializes once per process; isolate its enabled configuration
// from all other middleware tests and from the developer's environment.
func TestAPIKeyAuthConversationAndHeaderScopesCoexist(t *testing.T) {
	const helper = "SUB2API_TEST_AUTH_CONVERSATION_SCOPES"
	if os.Getenv(helper) != "1" {
		binary, err := os.Executable()
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, "-test.run=^TestAPIKeyAuthConversationAndHeaderScopesCoexist$", "-test.v")
		cmd.Env = append(os.Environ(), helper+"=1")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, string(output))
		return
	}
	gin.SetMode(gin.TestMode)
	type archive struct {
		ID        string
		UserID    int64  `json:"user_id"`
		KeyID     int64  `json:"key_id"`
		AccountID int64  `json:"account_id"`
		Request   []byte `json:"request"`
		Response  []byte `json:"response"`
		Complete  bool   `json:"complete"`
		Protocol  string `json:"protocol"`
		Reason    string `json:"reason"`
		Frames    []struct {
			Body []byte `json:"body"`
		} `json:"frames"`
	}
	rows := make(chan archive, 16)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"version": 1, "enabled": true, "capture_version": 2, "excluded_user_ids": []int64{99}})
			return
		}
		var wire struct {
			archive
			BodySHA256 string `json:"body_sha256"`
		}
		if json.NewDecoder(r.Body).Decode(&wire) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		rows <- wire.archive
		_ = json.NewEncoder(w).Encode(map[string]any{"accepted": true, "id": wire.ID, "body_sha256": wire.BodySHA256})
	}))
	defer sink.Close()
	t.Setenv("CONVERSATION_LOGS_URL", sink.URL)
	t.Setenv("CONVERSATION_LOGS_TOKEN", strings.Repeat("a", 32))
	require.Eventually(t, func() bool {
		return conversationlog.Enabled(conversationlog.Bind(context.Background(), 7, 100, ""))
	}, 5*time.Second, 10*time.Millisecond)
	const requestBody = `{"model":"k3.1-pro","messages":[],"user_id":999,"n":1.2300}`
	const responseBody = `{"choices":[],"n":1.2300}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != requestBody || r.Header.Get("x-identity") != "7/100/101" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, responseBody)
	}))
	defer upstream.Close()
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	for _, mode := range []string{config.RunModeSimple, config.RunModeStandard} {
		for _, google := range []bool{false, true} {
			t.Run(mode+map[bool]string{false: "/native", true: "/google"}[google], func(t *testing.T) {
				group := &service.Group{ID: 101, Status: service.StatusActive, Platform: service.PlatformAnthropic, Hydrated: true}
				key := &service.APIKey{ID: 100, UserID: 7, Status: service.StatusActive, GroupID: &group.ID, Group: group,
					User: &service.User{ID: 7, Status: service.StatusActive, Balance: 10, Concurrency: 3}}
				cfg := &config.Config{RunMode: mode}
				repo := &stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) { return key, nil }}
				svc := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)
				router := gin.New()
				if google {
					router.Use(APIKeyAuthWithSubscriptionGoogle(svc, nil, cfg))
				} else {
					router.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
				}
				router.POST("/v1/chat/completions", func(c *gin.Context) {
					ctx := c.Request.Context()
					require.True(t, conversationlog.Enabled(ctx))
					out, err := http.NewRequestWithContext(conversationlog.WithAccount(ctx, 3), http.MethodPost, upstream.URL+"/v1/chat/completions", strings.NewReader(requestBody))
					require.NoError(t, err)
					account := &service.Account{ID: 3, Type: service.AccountTypeAPIKey, Platform: service.PlatformOpenAI,
						Credentials: map[string]any{"header_override_enabled": true, "header_overrides": map[string]any{"x-identity": "{{user_id}}/{{api_key_id}}/{{group_id}}"}}}
					account.ApplyHeaderOverrides(ctx, out.Header)
					resp, err := conversationlog.WrapTransport(transport).RoundTrip(out)
					require.NoError(t, err)
					body, err := io.ReadAll(resp.Body)
					require.NoError(t, err)
					require.NoError(t, resp.Body.Close())
					require.Equal(t, http.StatusOK, resp.StatusCode)
					require.Equal(t, responseBody, string(body))
					conversationlog.RecordFrame(ctx, 3, "out", []byte(requestBody), false)
					c.Status(http.StatusOK)
				})
				req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				req.Header.Set("x-api-key", "test-key")
				req.Header.Set("x-goog-api-key", "test-key")
				req.Header.Set("x-user-id", "999")
				req.Header.Set("x-api-key-id", "999")
				req.Header.Set("x-group-id", "999")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				seen := map[string]bool{}
				for range 2 {
					select {
					case row := <-rows:
						require.Equal(t, int64(7), row.UserID)
						require.Equal(t, int64(100), row.KeyID)
						require.Equal(t, int64(3), row.AccountID)
						if row.Protocol == "WebSocket" {
							require.False(t, row.Complete)
							require.Equal(t, "session_closed", row.Reason)
							require.Len(t, row.Frames, 1)
							require.Equal(t, requestBody, string(row.Frames[0].Body))
						} else {
							require.True(t, row.Complete)
							require.Equal(t, requestBody, string(row.Request))
							require.Equal(t, responseBody, string(row.Response))
						}
						seen[row.Protocol] = true
					case <-time.After(5 * time.Second):
						t.Fatal("authenticated archive or deferred WebSocket finalization missing")
					}
				}
				require.Len(t, seen, 2)
			})
		}
	}
	ctx := conversationlog.Bind(context.Background(), 99, 100, "")
	require.False(t, conversationlog.Enabled(ctx), "excluded users must not acquire a collector scope")
}

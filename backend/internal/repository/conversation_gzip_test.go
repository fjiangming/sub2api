package repository

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/conversationlog"
	"github.com/stretchr/testify/require"
)

func TestHTTPUpstreamConversationGzip(t *testing.T) {
	// The collector and its cached policy live for the lifetime of the process.
	if os.Getenv("SUB2API_GZIP_TEST_CHILD") != "1" {
		executable, err := os.Executable()
		require.NoError(t, err)
		cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestHTTPUpstreamConversationGzip$", "-test.timeout=30s")
		cmd.Env = append(os.Environ(), "SUB2API_GZIP_TEST_CHILD=1")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		return
	}

	type record struct {
		tailArchive
		Model string `json:"model"`
	}
	archives := make(chan record, 16)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"version":1,"enabled":true,"capture_version":2,"model_filter_version":1,"model_filter_enabled":true,"allowed_models":["glm-5.3"]}`)
			return
		}
		var a record
		if json.NewDecoder(r.Body).Decode(&a) != nil || a.BodySHA256 != a.digest() {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		archives <- a
		_ = json.NewEncoder(w).Encode(map[string]any{"accepted": true, "id": a.ID, "body_sha256": a.BodySHA256})
	}))
	defer receiver.Close()
	t.Setenv("CONVERSATION_LOGS_URL", receiver.URL)
	t.Setenv("CONVERSATION_LOGS_TOKEN", strings.Repeat("fixture-", 8))
	require.Eventually(t, func() bool {
		return conversationlog.Enabled(conversationlog.Bind(t.Context(), 1, 2, "fixture"))
	}, 5*time.Second, 10*time.Millisecond)

	large := strings.Replace(gzipRepeatableJSON(), "{", "{\n  \"extra\": 1.2300, ", 1)
	for _, tc := range []struct {
		name, raw     string
		tls, compress bool
	}{
		{"filtered", strings.Replace(large, "glm-5.3", "not-selected", 1), false, true},
		{"http", large, false, true},
		{"tls", large + "\n", true, true},
		{"small", `{"model":"glm-5.3","messages":[]}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const reply = `{"usage":{"total_tokens":17}}`
			var calls atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var body io.Reader = r.Body
				if tc.compress {
					if r.Header.Get("Content-Encoding") != "gzip" || r.ContentLength >= int64(len(tc.raw)) {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					z, err := gzip.NewReader(r.Body)
					if err != nil {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					defer func() { _ = z.Close() }()
					body = z
				} else if r.Header.Get("Content-Encoding") != "" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				data, err := io.ReadAll(body)
				if err != nil || string(data) != tc.raw {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_, _ = io.WriteString(w, reply)
			})
			server := httptest.NewUnstartedServer(handler)
			if tc.tls {
				server.StartTLS()
			} else {
				server.Start()
			}
			defer server.Close()
			s, do := lifecycleClient(t, server, tc.tls)
			s.cfg = newGzipTestService("127.0.0.1").cfg
			// Keep the fixture's pool key and its trusted TLS transport.
			s.cfg.Gateway.ResponseHeaderTimeout = -1
			ctx := conversationlog.Bind(t.Context(), 1, 2, "fixture")
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/chat/completions", strings.NewReader(tc.raw))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			resp, err := do(req)
			require.NoError(t, err)
			data, err := io.ReadAll(resp.Body)
			require.NoError(t, resp.Body.Close())
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			require.Equal(t, reply, string(data))
			require.Equal(t, int32(1), calls.Load())
			if tc.name == "filtered" {
				// The next allowed request must be the first archive delivered.
				return
			}
			select {
			case a := <-archives:
				require.True(t, a.Complete, a.Reason)
				require.Equal(t, "glm-5.3", a.Model)
				require.Equal(t, tc.raw, string(a.Request))
				require.Equal(t, reply, string(a.Response))
			case <-time.After(3 * time.Second):
				t.Fatal("missing archive for the selected model")
			}
		})
	}
}

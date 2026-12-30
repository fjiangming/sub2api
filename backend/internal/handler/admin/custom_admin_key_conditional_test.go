//go:build unit

package admin

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type scopedConditionalStub struct {
	service.AdminService
	calls int
}

func (s *scopedConditionalStub) ScopedConditionalUpdate(_ context.Context, id int64, in service.ConditionalAccountUpdate) (*service.Account, error) {
	s.calls++
	return &service.Account{ID: id, Name: "PRIVATE", Credentials: map[string]any{"api_key": "PRIVATE"}, Priority: 10, Schedulable: *in.Schedulable, UpdatedAt: time.Now()}, nil
}

func TestScopedAdminConditionalEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	old := service.DefaultIdempotencyCoordinator()
	t.Cleanup(func() { service.SetDefaultIdempotencyCoordinator(old) })
	stub := &scopedConditionalStub{}
	handler := &AccountHandler{adminService: stub}
	router := gin.New()
	router.Use(handler.ScopedAdminKeyAccounts)
	router.POST("/api/v1/admin/accounts/:id/conditional-update", handler.ConditionalUpdate)
	body := `{"group_id":"12","expected_updated_at":"2026-12-22T12:00:00Z","expected_schedulable":false,"expected_priority":10,"model":"gpt-test","platform":"openai","type":"apikey","valid_until":"2026-12-22T12:00:12Z","schedulable":true}`
	key := "6362ae0d-b046-4280-8961-94c3f775e31a"
	request := func(id, raw, k string, principal *adminaccess.Principal) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/admin/accounts/"+id+"/conditional-update", strings.NewReader(raw))
		if principal != nil {
			req = req.WithContext(adminaccess.WithPrincipal(req.Context(), principal))
		}
		req.Header.Set("Idempotency-Key", k)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	principal := &adminaccess.Principal{KeyID: "restricted", Policy: adminaccess.Policy{Rules: []adminaccess.Rule{{Permissions: []string{"accounts.conditional.schedulable"}, GroupIDs: []int64{12}, AccountTypes: []string{"apikey"}}}}}
	require.Equal(t, 403, request("9", body, key, nil).Code)
	require.Equal(t, 403, request("9", body, key, &adminaccess.Principal{Policy: adminaccess.Policy{FullAccess: true}}).Code)
	require.Equal(t, 400, request("9", body, "", principal).Code)
	require.Equal(t, 400, request("9", body+"{}", key, principal).Code)
	require.Equal(t, 400, request("9", strings.Replace(body, `"schedulable":true`, `"rate_multiplier":0`, 1), key, principal).Code)
	service.SetDefaultIdempotencyCoordinator(nil)
	require.Equal(t, 503, request("9", body, key, principal).Code)
	service.SetDefaultIdempotencyCoordinator(service.NewIdempotencyCoordinator(newMemoryIdempotencyRepoStub(), service.DefaultIdempotencyConfig()))
	for i := 0; i < 2; i++ {
		w := request("9", body, key, principal)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "PRIVATE")
		require.Contains(t, w.Body.String(), `"id":"9"`)
		require.Contains(t, w.Body.String(), key)
		if i == 1 {
			require.Equal(t, "true", w.Header().Get("X-Idempotency-Replayed"))
		}
	}
	require.NotEqual(t, 200, request("10", body, key, principal).Code)
	require.Equal(t, 1, stub.calls)
}

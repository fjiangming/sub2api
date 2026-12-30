package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ConditionalUpdate is not a general administrator endpoint. Old deployments
// and unrestricted credentials must never fall back to an unconditional PUT.
func (h *AccountHandler) ConditionalUpdate(c *gin.Context) {
	if adminaccess.RestrictedFromContext(c.Request.Context()) == nil {
		response.Error(c, http.StatusForbidden, "仅允许受限管理密钥")
		return
	}
	id, idErr := strconv.ParseInt(c.Param("id"), 10, 64)
	key := c.GetHeader("Idempotency-Key")
	action, keyErr := uuid.Parse(key)
	var input service.ConditionalAccountUpdate
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	decoder.DisallowUnknownFields()
	if idErr != nil || id <= 0 || keyErr != nil || action == uuid.Nil || action.String() != key ||
		decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		response.Error(c, http.StatusBadRequest, "条件变更参数无效")
		return
	}
	api, ok := h.adminService.(interface {
		ScopedConditionalUpdate(context.Context, int64, service.ConditionalAccountUpdate) (*service.Account, error)
	})
	if !ok || service.DefaultIdempotencyCoordinator() == nil {
		response.Error(c, http.StatusServiceUnavailable, "条件变更服务不可用")
		return
	}
	payload := gin.H{"id": strconv.FormatInt(id, 10), "input": input}
	result, err := executeAdminIdempotent(c, "admin.accounts.conditional-update", payload, service.DefaultWriteIdempotencyTTL(), func(ctx context.Context) (any, error) {
		account, err := api.ScopedConditionalUpdate(ctx, id, input)
		if err != nil {
			return nil, err
		}
		return gin.H{"id": strconv.FormatInt(id, 10), "action_id": key, "priority": account.Priority,
			"schedulable": account.Schedulable, "updated_at": account.UpdatedAt.UTC().Format(time.RFC3339Nano)}, nil
	})
	if err != nil {
		scopedAdminAccountError(c, err)
		return
	}
	if result.Replayed {
		c.Header("X-Idempotency-Replayed", "true")
	}
	response.Success(c, result.Data)
}

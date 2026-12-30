package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// ConditionalAccountUpdate is deliberately not an UpdateAccountInput. Only one
// property may change; the others are assertions checked against the locked row.
type ConditionalAccountUpdate struct {
	GroupID             int64     `json:"group_id,string"`
	UpdatedAt           time.Time `json:"expected_updated_at"`
	ExpectedPriority    *int      `json:"expected_priority"`
	ExpectedSchedulable *bool     `json:"expected_schedulable"`
	Platform            string    `json:"platform"`
	Type                string    `json:"type"`
	Model               string    `json:"model"`
	ValidUntil          time.Time `json:"valid_until"`
	Priority            *int      `json:"priority"`
	Schedulable         *bool     `json:"schedulable"`
}

func (in ConditionalAccountUpdate) permission() (string, error) {
	if in.GroupID <= 0 || in.UpdatedAt.IsZero() || in.ExpectedPriority == nil ||
		in.ExpectedSchedulable == nil || in.ValidUntil.IsZero() || in.Platform == "" || in.Type == "" ||
		strings.TrimSpace(in.Model) == "" || len(in.Model) > 100 ||
		(in.Priority == nil) == (in.Schedulable == nil) ||
		in.Priority != nil && (*in.Priority < 0 || *in.Priority > 100000 || *in.Priority == *in.ExpectedPriority) ||
		in.Schedulable != nil && *in.Schedulable == *in.ExpectedSchedulable {
		return "", infraerrors.BadRequest("SCOPED_CONDITION_INPUT", "无效的条件变更")
	}
	if in.Priority != nil {
		return "accounts.conditional.priority", nil
	}
	return "accounts.conditional.schedulable", nil
}

func (in ConditionalAccountUpdate) matches(account *Account, now time.Time) bool {
	if _, err := in.permission(); err != nil || account == nil || !in.ValidUntil.After(now) ||
		in.ValidUntil.After(now.Add(30*time.Second)) || account.IsShadow() || len(account.GroupIDs) != 1 ||
		account.GroupIDs[0] != in.GroupID || !in.UpdatedAt.Equal(account.UpdatedAt) ||
		account.Priority != *in.ExpectedPriority || account.Schedulable != *in.ExpectedSchedulable ||
		account.Platform != in.Platform || account.Type != in.Type || account.Concurrency <= 0 ||
		account.ExpiresAt != nil && !account.ExpiresAt.After(now) || in.Priority != nil && !account.Schedulable {
		return false
	}
	candidate := *account
	candidate.Schedulable = true
	return candidate.IsSchedulable() && candidate.IsModelSupported(in.Model)
}

func (s *adminServiceImpl) ScopedConditionalUpdate(ctx context.Context, id int64, input ConditionalAccountUpdate) (*Account, error) {
	permission, err := input.permission()
	if err != nil {
		return nil, err
	}
	if id <= 0 || adminaccess.RestrictedFromContext(ctx) == nil {
		return nil, infraerrors.Forbidden("SCOPED_CONDITION_REQUIRED", "仅允许受限身份")
	}
	repo, ok := s.accountRepo.(interface {
		ScopedConditionalField(context.Context, int64, ConditionalAccountUpdate) (*Account, error)
	})
	if !ok {
		return nil, fmt.Errorf("条件变更需要事务存储")
	}
	return s.ScopedAdminWrite(ctx, id, permission, nil, func(txctx context.Context, a *Account) (*Account, error) {
		if !input.matches(a, time.Now()) {
			return nil, infraerrors.Conflict("SCOPED_CONDITION_CHANGED", "账户条件已变更")
		}
		return repo.ScopedConditionalField(txctx, id, input)
	})
}

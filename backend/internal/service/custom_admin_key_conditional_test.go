//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/stretchr/testify/require"
)

func TestScopedAdminConditionalPreconditions(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	expires := now.Add(time.Minute)
	before := now.Add(-time.Minute)
	priority, next, on, off := 10, 5, true, false
	a := Account{ID: 21, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Status: StatusActive, Concurrency: 2,
		Priority: priority, Schedulable: false, GroupIDs: []int64{12}, UpdatedAt: now, ExpiresAt: &expires}
	in := ConditionalAccountUpdate{GroupID: 12, UpdatedAt: now, ExpectedPriority: &priority, ExpectedSchedulable: &off,
		ValidUntil: now.Add(10 * time.Second), Type: a.Type, Platform: a.Platform, Model: "gpt-test", Schedulable: &on}
	require.True(t, in.matches(&a, now))
	require.False(t, a.Schedulable)
	perm, err := in.permission()
	require.NoError(t, err)
	require.Equal(t, "accounts.conditional.schedulable", perm)
	for name, change := range map[string]func(*Account, *ConditionalAccountUpdate){
		"stale version":      func(a *Account, _ *ConditionalAccountUpdate) { a.UpdatedAt = now.Add(time.Microsecond) },
		"shared":             func(a *Account, _ *ConditionalAccountUpdate) { a.GroupIDs = []int64{12, 13} },
		"moved":              func(a *Account, _ *ConditionalAccountUpdate) { a.GroupIDs = []int64{14} },
		"manual edit":        func(a *Account, _ *ConditionalAccountUpdate) { a.Schedulable = true },
		"different priority": func(a *Account, _ *ConditionalAccountUpdate) { a.Priority = 12 },
		"cooldown":           func(a *Account, _ *ConditionalAccountUpdate) { a.TempUnschedulableUntil = &expires },
		"limited":            func(a *Account, _ *ConditionalAccountUpdate) { a.RateLimitResetAt = &expires },
		"overload":           func(a *Account, _ *ConditionalAccountUpdate) { a.OverloadUntil = &expires },
		"unavailable":        func(a *Account, _ *ConditionalAccountUpdate) { a.Status = "error" },
		"expires":            func(a *Account, _ *ConditionalAccountUpdate) { a.ExpiresAt = &before },
		"shadow":             func(a *Account, _ *ConditionalAccountUpdate) { id := int64(3); a.ParentAccountID = &id },
		"identity":           func(a *Account, _ *ConditionalAccountUpdate) { a.Type = "oauth" },
		"mapping": func(a *Account, _ *ConditionalAccountUpdate) {
			a.Credentials = map[string]any{"model_mapping": map[string]any{"other": "other"}}
		},
		"multiple fields":  func(_ *Account, in *ConditionalAccountUpdate) { in.Priority = &next },
		"missing old flag": func(_ *Account, in *ConditionalAccountUpdate) { in.ExpectedSchedulable = nil },
		"no-op":            func(_ *Account, in *ConditionalAccountUpdate) { in.Schedulable = &off },
		"too long":         func(_ *Account, in *ConditionalAccountUpdate) { in.ValidUntil = expires },
		"expired":          func(_ *Account, in *ConditionalAccountUpdate) { in.ValidUntil = now },
	} {
		t.Run(name, func(t *testing.T) {
			account, update := a, in
			change(&account, &update)
			require.False(t, update.matches(&account, now))
		})
	}
	in.Schedulable = nil
	in.Priority = &next
	require.False(t, in.matches(&a, now))
	a.Schedulable = true
	in.ExpectedSchedulable = &on
	require.True(t, in.matches(&a, now))
	perm, err = in.permission()
	require.NoError(t, err)
	require.Equal(t, "accounts.conditional.priority", perm)
}

func TestScopedAdminConditionalPermissions(t *testing.T) {
	path := "/api/v1/admin/accounts/:id/conditional-update"
	for _, permission := range []string{"accounts.conditional.schedulable", "accounts.conditional.priority"} {
		policy := adminaccess.Policy{Rules: []adminaccess.Rule{{GroupIDs: []int64{12}, Permissions: []string{permission}, AccountTypes: []string{"apikey"}}}}
		require.NoError(t, adminaccess.ValidatePolicy(policy))
		require.True(t, adminaccess.RouteAllowed(policy, "POST", path))
		require.False(t, adminaccess.RouteAllowed(policy, "PUT", "/api/v1/admin/accounts/:id"))
		require.False(t, adminaccess.RouteAllowed(policy, "POST", "/api/v1/admin/accounts/:id/schedulable"))
		require.False(t, policy.AllowsAccount(permission, adminaccess.Account{GroupIDs: []int64{99}, Type: "apikey"}))
		require.False(t, policy.AllowsAccount(permission, adminaccess.Account{GroupIDs: []int64{12}, Type: "oauth"}))
		policy.Rules[0].Permissions = []string{"accounts.status", "accounts.schedule"}
		require.False(t, adminaccess.RouteAllowed(policy, "POST", path))
	}
}

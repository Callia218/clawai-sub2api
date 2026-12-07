//go:build integration

package repository

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyGroupSelectionPostgres(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	client := tx.Client()
	r := newAPIKeyRepositoryWithSQL(client, tx)
	u := mustCreateUser(t, client, &service.User{Email: "group-selection-pg@example.test"})
	other := mustCreateUser(t, client, &service.User{Email: "group-selection-other-pg@example.test"})
	makeGroup := func(name string) int64 {
		g := mustCreateGroup(t, client, &service.Group{Name: "selection-pg-" + name, RateMultiplier: 1, IsExclusive: true})
		return g.ID
	}
	a, b, c := makeGroup("a"), makeGroup("b"), makeGroup("c")
	key := &service.APIKey{UserID: u.ID, Key: "test-selection-postgres", Name: "Test Key", Status: service.StatusActive, GroupIDs: []int64{b, a, c}}
	require.NoError(t, r.Create(ctx, key))
	unrelated := &service.APIKey{UserID: other.ID, Key: "test-selection-other-postgres", Name: "Other Key", Status: service.StatusActive, GroupID: &a}
	require.NoError(t, r.Create(ctx, unrelated))
	assertSelection := func(ids ...int64) {
		t.Helper()
		got, err := r.GetByKeyForAuth(ctx, key.Key)
		require.NoError(t, err)
		require.Equal(t, ids, got.GroupIDs)
		require.Equal(t, ids[0], *got.GroupID)
	}
	assertSelection(b, a, c)
	hits, total, err := r.ListByUserID(ctx, u.ID, pagination.PaginationParams{Page: 1, PageSize: 10}, service.APIKeyListFilters{GroupID: &a})
	require.NoError(t, err)
	require.EqualValues(t, 1, total.Total)
	require.Len(t, hits, 1)
	cacheKey := fmt.Sprintf("%x", sha256.Sum256([]byte(key.Key)))
	clear := func() {
		t.Helper()
		_, err := tx.ExecContext(ctx, "DELETE FROM auth_cache_invalidation_outbox WHERE cache_key=$1", cacheKey)
		require.NoError(t, err)
	}
	checkEnqueued := func(label string) {
		t.Helper()
		var n int
		require.NoError(t, scanSingleRow(ctx, tx, "SELECT COUNT(*) FROM auth_cache_invalidation_outbox WHERE cache_key=$1", []any{cacheKey}, &n))
		require.Equal(t, 1, n, label)
		clear()
	}
	clear()
	_, err = tx.ExecContext(ctx, "UPDATE groups SET status='disabled' WHERE id=$1", c)
	require.NoError(t, err)
	checkEnqueued("secondary group revoked")
	assertSelection(b, a, c) // revocation must not silently promote/unbind a key
	_, err = tx.ExecContext(ctx, "INSERT INTO user_allowed_groups(user_id,group_id) VALUES($1,$2)", u.ID, a)
	require.NoError(t, err)
	clear()
	_, err = tx.ExecContext(ctx, "DELETE FROM user_allowed_groups WHERE user_id=$1 AND group_id=$2", u.ID, a)
	require.NoError(t, err)
	checkEnqueued("secondary access revoked")
	key.GroupIDs = []int64{b, a}
	require.NoError(t, r.Update(ctx, key, service.APIKeyUpdateFields{GroupIDs: true}))
	checkEnqueued("secondary removed, same default")
	assertSelection(b, a)
	// Mixed-version/rollback: old SQL does not know about group_ids at all.
	_, err = tx.ExecContext(ctx, "UPDATE api_keys SET group_id=$1 WHERE id=$2", c, key.ID)
	require.NoError(t, err)
	checkEnqueued("old writer changed default")
	assertSelection(c)

	key.GroupID = &b
	key.GroupIDs = []int64{b, a, c}
	require.NoError(t, r.Update(ctx, key, service.APIKeyUpdateFields{GroupIDs: true}))
	count, err := r.UpdateGroupIDByUserAndGroup(ctx, u.ID, a, b)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	assertSelection(b, c)
	otherKey, err := r.GetByID(ctx, unrelated.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{a}, otherKey.GroupIDs)
	count, err = r.ClearGroupIDByGroupID(ctx, b)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	assertSelection(c)

	// The DB enforces shape, bigint range, existence, uniqueness and default
	// consistency even if a caller bypasses the service. Isolate failed SQL.
	for _, bad := range []string{
		fmt.Sprintf(`[%d,%d]`, a, c), fmt.Sprintf(`[%d,%d]`, c, c), fmt.Sprintf(`[%d,0]`, c),
		fmt.Sprintf(`[%d,9223372036854775807]`, c), fmt.Sprintf(`[%d,9223372036854775808]`, c), fmt.Sprintf(`[%d,1.5]`, c),
		fmt.Sprintf(`[%d,"%d"]`, c, a), `[]`, `null`, `{}`,
	} {
		_, err = tx.ExecContext(ctx, "SAVEPOINT invalid_selection")
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, "UPDATE api_keys SET group_ids=$1::jsonb WHERE id=$2", bad, key.ID)
		require.Error(t, err, bad)
		_, err = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT invalid_selection")
		require.NoError(t, err)
	}
	assertSelection(c)
}

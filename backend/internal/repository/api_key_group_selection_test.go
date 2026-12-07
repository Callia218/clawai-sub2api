package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyGroupSelectionRepository(t *testing.T) {
	ctx := context.Background()
	r, client := newAPIKeyRepoSQLite(t)
	u := mustCreateAPIKeyRepoUser(t, ctx, client, "group-selection@example.test")
	first, err := client.Group.Create().SetName("first").Save(ctx)
	require.NoError(t, err)
	second, err := client.Group.Create().SetName("second").Save(ctx)
	require.NoError(t, err)
	ids := []int64{second.ID, first.ID}
	k := &service.APIKey{UserID: u.ID, Key: "test-group-selection", Name: "ordered", Status: service.StatusActive, GroupID: &second.ID, GroupIDs: ids}
	require.NoError(t, r.Create(ctx, k))
	auth, err := r.GetByKeyForAuth(ctx, k.Key)
	require.NoError(t, err)
	require.Equal(t, ids, auth.GroupIDs)
	require.Equal(t, &second.ID, auth.GroupID)
	require.Equal(t, second.ID, auth.Group.ID)

	page := pagination.PaginationParams{Page: 1, PageSize: 10}
	byUser, total, err := r.ListByUserID(ctx, u.ID, page, service.APIKeyListFilters{GroupID: &first.ID})
	require.NoError(t, err)
	require.EqualValues(t, 1, total.Total)
	require.Equal(t, ids, byUser[0].GroupIDs)
	byGroup, total, err := r.ListByGroupID(ctx, first.ID, page)
	require.NoError(t, err)
	require.EqualValues(t, 1, total.Total)
	require.Equal(t, k.ID, byGroup[0].ID)
	require.Equal(t, ids, byGroup[0].GroupIDs)
	count, err := r.CountByGroupID(ctx, first.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	invalidate, err := r.ListKeysByGroupID(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, []string{k.Key}, invalidate)

	stale, err := r.GetByID(ctx, k.ID)
	require.NoError(t, err)
	require.Equal(t, ids, stale.GroupIDs)
	// A legacy writer can only request a single group (including the same default).
	k.GroupID = &second.ID
	require.NoError(t, r.Update(ctx, k, service.APIKeyUpdateFields{GroupID: true}))
	stale.Name = "renamed"
	require.NoError(t, r.Update(ctx, stale, service.APIKeyUpdateFields{Name: true}))
	auth, err = r.GetByKeyForAuth(ctx, k.Key)
	require.NoError(t, err)
	require.Equal(t, []int64{second.ID}, auth.GroupIDs)
	invalidate, err = r.ListKeysByGroupID(ctx, first.ID)
	require.NoError(t, err)
	require.Empty(t, invalidate)
}

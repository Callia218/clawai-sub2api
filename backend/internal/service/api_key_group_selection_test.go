//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type keySelectionGroups struct {
	GroupRepository
	groups map[int64]*Group
}

func (r keySelectionGroups) GetByIDLite(_ context.Context, id int64) (*Group, error) {
	if g := r.groups[id]; g != nil {
		return g, nil
	}
	return nil, ErrGroupNotFound
}

func TestKeySelectionCreateValidatesEveryGroup(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		denied     bool
	}{
		{"ordered", `{"group_ids":[8,3,6]}`, false},
		{"matching scalar", `{"group_id":8,"group_ids":[8,3]}`, false},
		{"mismatched default", `{"group_id":3,"group_ids":[8,3]}`, true},
		{"nonpositive", `{"group_ids":[8,0]}`, true},
		{"duplicate", `{"group_ids":[8,3,8]}`, true},
		{"missing", `{"group_ids":[8,20]}`, true},
		{"inactive secondary", `{"group_ids":[8,7]}`, true},
		{"exclusive secondary", `{"group_ids":[8,9]}`, true},
		{"no subscription", `{"group_ids":[8,10]}`, true},
		{"future subscription", `{"group_ids":[8,12]}`, true},
		{"simple mode composite", `{"group_ids":[8,13]}`, true},
		{"unauthorized public", `{"group_ids":[8,11]}`, true},
		{"empty with default", `{"group_id":8,"group_ids":[]}`, true},
		{"empty is not legacy unbound", `{"group_ids":[]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, cache := newCreateLimitStubs()
			s := newCreateLimitService(repo, cache, 0, 0)
			s.cfg.RunMode = config.RunModeSimple
			s.userRepo = &visibilityUserRepo{user: &User{ID: 1, Status: StatusActive, RestrictPublicGroups: true, AllowedGroups: []int64{8, 3, 7, 13}}}
			s.groupRepo = keySelectionGroups{groups: map[int64]*Group{
				8: {ID: 8, Status: StatusActive}, 3: {ID: 3, IsExclusive: true, Status: StatusActive},
				6: {ID: 6, SubscriptionType: SubscriptionTypeSubscription, Status: StatusActive},
				7: {ID: 7, Status: StatusDisabled}, 9: {ID: 9, IsExclusive: true, Status: StatusActive},
				10: {ID: 10, SubscriptionType: SubscriptionTypeSubscription, Status: StatusActive}, 11: {ID: 11, Status: StatusActive},
				12: {ID: 12, SubscriptionType: SubscriptionTypeSubscription, Status: StatusActive}, 13: {ID: 13, Status: StatusActive, Platform: PlatformComposite},
			}}
			s.userSubRepo = keySelectionSubs{}
			var req CreateAPIKeyRequest
			require.NoError(t, json.Unmarshal([]byte(tc.body), &req))
			key, err := s.Create(context.Background(), 1, req)
			if tc.denied {
				require.Error(t, err)
				require.Empty(t, repo.created)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, key.GroupID)
			require.Equal(t, int64(8), *key.GroupID)
			require.Equal(t, req.GroupIDs, key.GroupIDs)
			require.Equal(t, int64(8), key.Group.ID)
		})
	}
}

type keySelectionSubs struct{ UserSubscriptionRepository }

func (keySelectionSubs) GetActiveByUserIDAndGroupID(_ context.Context, userID, groupID int64) (*UserSubscription, error) {
	if userID == 1 && groupID == 12 {
		return &UserSubscription{UserID: 1, GroupID: 12, Status: SubscriptionStatusActive, StartsAt: time.Now().Add(time.Hour), ExpiresAt: time.Now().Add(2 * time.Hour)}, nil
	}
	if userID != 1 || groupID != 6 {
		return nil, ErrSubscriptionNotFound
	}
	return &UserSubscription{UserID: 1, GroupID: 6, Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func TestKeySelectionRejectsPreviousSnapshot(t *testing.T) {
	s := &APIKeyService{}
	_, used, err := s.applyAuthCacheEntry("test", &APIKeyAuthCacheEntry{Snapshot: &APIKeyAuthSnapshot{Version: 28}})
	require.NoError(t, err)
	require.False(t, used, "a v28 snapshot silently omits the selection; re-read the repository instead")
}

package service

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type routingTestUser struct {
	UserRepository
	user User
}

func (r *routingTestUser) GetByID(_ context.Context, id int64) (*User, error) {
	if r.user.ID != id {
		return nil, ErrUserNotFound
	}
	return &r.user, nil
}

type routingTestGroups struct {
	GroupRepository
	rows map[int64]*Group
}

func (r routingTestGroups) GetByIDLite(_ context.Context, id int64) (*Group, error) {
	if g := r.rows[id]; g != nil {
		return g, nil
	}
	return nil, ErrGroupNotFound
}

type routingTestSubs struct {
	UserSubscriptionRepository
	rows []UserSubscription
	err  error
}

func (r *routingTestSubs) ListActiveByUserID(_ context.Context, _ int64) ([]UserSubscription, error) {
	return r.rows, r.err
}

type routingTestAccounts struct {
	AccountRepository
	rows map[int64][]Account
	err  error
}

func (r *routingTestAccounts) ListModelAvailabilityCandidates(_ context.Context, id *int64, _ []string, includeGrouped bool) ([]Account, error) {
	if id == nil || includeGrouped {
		return nil, errors.New("unscoped account lookup")
	}
	return r.rows[*id], r.err
}

type routingTestChannels struct {
	ChannelRepository
	byGroup  map[int64]int64
	channels map[int64]*Channel
	err      error
}

func (r routingTestChannels) GetChannelIDByGroupID(_ context.Context, id int64) (int64, error) {
	return r.byGroup[id], r.err
}
func (r routingTestChannels) GetByID(_ context.Context, id int64) (*Channel, error) {
	return r.channels[id], r.err
}

func keyGroupRoutingTestAccount(id int64, platform string, mapping map[string]any) Account {
	return Account{ID: id, Platform: platform, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Credentials: map[string]any{"model_mapping": mapping}}
}

// routingTestKeys is the authoritative credential row used by the live
// membership re-read. Tests mutate rows[100] to simulate an edit that the
// authentication cache has not observed yet.
type routingTestKeys struct {
	APIKeyRepository
	rows   map[int64]*APIKey
	getErr error
}

func (r *routingTestKeys) GetByID(_ context.Context, id int64) (*APIKey, error) {
	if r.getErr != nil {
		return nil, r.getErr
	}
	if live := r.rows[id]; live != nil {
		snapshot := *live
		return &snapshot, nil
	}
	return nil, ErrAPIKeyNotFound
}

func routingTestService() (*APIKeyService, *APIKey, *routingTestUser, routingTestGroups, *routingTestSubs, *routingTestAccounts) {
	primary := int64(7)
	user := &routingTestUser{user: User{ID: 4, Status: StatusActive, RestrictPublicGroups: true, AllowedGroups: []int64{7, 8, 9}}}
	groups := routingTestGroups{rows: map[int64]*Group{
		7: {ID: 7, Platform: PlatformOpenAI, Status: StatusActive, RateMultiplier: 3},
		8: {ID: 8, Platform: PlatformGemini, Status: StatusActive, RateMultiplier: 2},
		9: {ID: 9, Platform: PlatformDeepseek, Status: StatusActive, RateMultiplier: 1},
	}}
	subs := &routingTestSubs{}
	accounts := &routingTestAccounts{rows: map[int64][]Account{
		7: {keyGroupRoutingTestAccount(70, PlatformOpenAI, nil)},
		8: {keyGroupRoutingTestAccount(80, PlatformGemini, nil)},
		9: {keyGroupRoutingTestAccount(90, PlatformDeepseek, nil)},
	}}
	keys := &routingTestKeys{rows: map[int64]*APIKey{
		100: {ID: 100, UserID: 4, Key: "fixture-live", Status: StatusActive, GroupID: &primary, GroupIDs: []int64{7, 8, 9}},
	}}
	s := &APIKeyService{apiKeyRepo: keys, userRepo: user, groupRepo: groups, userSubRepo: subs, routingAccountRepo: accounts, routingChannelRepo: routingTestChannels{}}
	key := &APIKey{ID: 100, UserID: 4, Key: "fixture-live", Status: StatusActive, GroupID: &primary, GroupIDs: []int64{7, 8, 9}, Group: &Group{ID: primary, Platform: PlatformOpenAI, RateMultiplier: 99}, User: &User{ID: 4, Status: StatusActive, AllowedGroups: []int64{777}}}
	return s, key, user, groups, subs, accounts
}

func TestMultiGroupRoutingSelectsOnlyGroundedModelsAndKeepsCachedKeyUntouched(t *testing.T) {
	s, key, user, groups, _, accounts := routingTestService()
	groups.rows[8].FallbackGroupID = &groups.rows[9].ID
	groups.rows[8].FallbackGroupIDOnInvalidRequest = &groups.rows[9].ID
	groups.rows[8].ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{"gemini-4-argon", "site-alias", "invented-alias"}}
	accounts.rows[8] = append(accounts.rows[8], keyGroupRoutingTestAccount(81, PlatformGemini, map[string]any{"site-alias": "upstream-only"}))
	for _, tc := range []struct {
		model string
		want  int64
	}{
		{"gpt-6.2-astra", 7}, {"gemini-4-argon", 8}, {"site-alias", 8}, {"deepseek-flash", 9},
		{"gpt-invented", 0}, {"gemini-future-model", 0}, {"invented-alias", 0}, {"gemini-4-carbon", 0}, {"upstream-only", 0},
	} {
		t.Run(tc.model, func(t *testing.T) {
			got, err := s.SelectRequestGroup(context.Background(), key, tc.model, "/v1/chat/completions")
			if tc.want == 0 {
				require.Equal(t, http.StatusNotFound, infraerrors.Code(err))
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.NotSame(t, key, got)
			require.Equal(t, tc.want, *got.GroupID)
			require.Equal(t, tc.want, got.Group.ID)
			require.Equal(t, groups.rows[tc.want].RateMultiplier, got.Group.RateMultiplier)
			require.True(t, got.Group.Hydrated)
			require.NotSame(t, groups.rows[tc.want], got.Group)
			require.Nil(t, got.Group.FallbackGroupID)
			require.Nil(t, got.Group.FallbackGroupIDOnInvalidRequest)
			require.Equal(t, user.user.AllowedGroups, got.User.AllowedGroups)
			require.NotSame(t, &user.user, got.User)
			require.Equal(t, int64(7), *key.GroupID)
			require.Equal(t, float64(99), key.Group.RateMultiplier)
			require.Equal(t, []int64{777}, key.User.AllowedGroups)
		})
	}
	require.NotNil(t, groups.rows[8].FallbackGroupID)
}

func TestMultiGroupRoutingAmbiguityAndPrimarySelectionAgreeWithCatalog(t *testing.T) {
	s, key, _, _, _, accounts := routingTestService()
	for i, id := range []int64{7, 8, 9} {
		mapping := map[string]any{"shared": "mapped-target"}
		if i > 0 {
			mapping["ambiguous"] = "other-target"
		}
		if i == 1 {
			mapping["only-secondary"] = "upstream-id"
		}
		a := accounts.rows[id][0]
		a.Credentials["model_mapping"] = mapping
	}
	ids, err := s.ListRequestGroupModels(context.Background(), key, "/v1/models")
	require.NoError(t, err)
	require.Equal(t, []string{"only-secondary", "shared"}, ids)
	got, err := s.SelectRequestGroup(context.Background(), key, "shared", "/v1/responses")
	require.NoError(t, err)
	require.Equal(t, int64(7), *got.GroupID)
	got, err = s.SelectRequestGroup(context.Background(), key, "ambiguous", "/v1/chat/completions")
	require.Nil(t, got)
	require.Equal(t, http.StatusConflict, infraerrors.Code(err))
	require.Equal(t, "MODEL_GROUP_AMBIGUOUS", infraerrors.Reason(err))
}

func TestMultiGroupRoutingChecksCurrentEntitlementsAndRevokedPrimary(t *testing.T) {
	s, key, user, groups, subs, accounts := routingTestService()
	groups.rows[7].IsExclusive = true
	groups.rows[8].SubscriptionType = SubscriptionTypeSubscription
	user.user.AllowedGroups = []int64{8, 9}
	subs.rows = []UserSubscription{{GroupID: 8, UserID: 4, Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(-time.Minute)}, {GroupID: 8, UserID: 5, Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(time.Hour)}}
	ids, err := s.ListRequestGroupModels(context.Background(), key, "/v1/models")
	require.NoError(t, err)
	require.Contains(t, ids, "deepseek-flash")
	require.NotContains(t, ids, "gemini-4-argon")
	require.NotContains(t, ids, "gpt-6.2-astra")
	got, err := s.SelectRequestGroup(context.Background(), key, "", "/v1/usage")
	require.Nil(t, got)
	require.Equal(t, http.StatusForbidden, infraerrors.Code(err))
	got, err = s.SelectRequestGroup(context.Background(), key, "", "/backend-api/codex/models")
	require.Nil(t, got)
	require.Equal(t, http.StatusForbidden, infraerrors.Code(err))
	subs.rows = append(subs.rows, UserSubscription{GroupID: 8, UserID: 4, Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(time.Hour)})
	for _, id := range []int64{8, 9} {
		accounts.rows[id][0].Credentials["model_mapping"] = map[string]any{"both": "target"}
	}
	got, err = s.SelectRequestGroup(context.Background(), key, "", "/v1/models")
	require.NoError(t, err)
	require.Equal(t, int64(8), *got.GroupID)
	require.Equal(t, []int64{7, 8, 9}, got.GroupIDs)
	ids, err = s.ListRequestGroupModels(context.Background(), got, "/v1/models")
	require.NoError(t, err)
	require.Empty(t, ids, "listing context is not a new tie-break primary")
	groups.rows[8].Status = StatusDisabled
	delete(groups.rows, 9)
	ids, err = s.ListRequestGroupModels(context.Background(), key, "/v1/models")
	require.Nil(t, ids)
	require.Equal(t, http.StatusForbidden, infraerrors.Code(err))
}

func TestMultiGroupRoutingNeverReturnsPartialCatalogOnRepositoryError(t *testing.T) {
	s, key, _, _, subs, accounts := routingTestService()
	for _, target := range []*error{&subs.err, &accounts.err} {
		*target = errors.New("private repository message")
		got, err := s.SelectRequestGroup(context.Background(), key, "deepseek-flash", "/v1/responses")
		require.Nil(t, got)
		require.Equal(t, http.StatusServiceUnavailable, infraerrors.Code(err))
		require.NotContains(t, infraerrors.Message(err), "private")
		ids, err := s.ListRequestGroupModels(context.Background(), key, "/v1/models")
		require.Nil(t, ids)
		require.Equal(t, http.StatusServiceUnavailable, infraerrors.Code(err))
		*target = nil
	}
}

func TestMultiGroupRoutingEndpointAndAccountEvidence(t *testing.T) {
	s, key, _, groups, _, accounts := routingTestService()
	groups.rows[9].Platform = PlatformAntigravity
	accounts.rows[9] = []Account{keyGroupRoutingTestAccount(90, PlatformAntigravity, map[string]any{"grounded-ag": "claude-sonnet-4-6", "gemini-4-argon": "gemini-4-argon"})}
	for _, tc := range []struct {
		path, model string
		want        int64
	}{
		{"/antigravity/v1/messages", "grounded-ag", 9}, {"/antigravity/v1/messages", "gpt-6.2-astra", 0},
		{"/antigravity/v1beta/models/gemini-4-argon:generateContent", "gemini-4-argon", 9}, {"/v1beta/models/gemini-4-argon:generateContent", "gemini-4-argon", 8},
		{"/v1/messages", "gpt-6.2-astra", 0}, {"/v1/embeddings", "gemini-4-argon", 0},
		{"/v1/images/generations", "gpt-image-2", 0}, {"/v1/live", "gpt-6.2-astra", 0},
	} {
		t.Run(tc.path+tc.model, func(t *testing.T) {
			got, err := s.SelectRequestGroup(context.Background(), key, tc.model, tc.path)
			if tc.want == 0 {
				require.Error(t, err)
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, *got.GroupID)
		})
	}
	groups.rows[7].AllowImageGeneration = true
	groups.rows[7].AllowMessagesDispatch = true
	for _, tc := range [][2]string{{"/v1/images/generations", "gpt-image-2"}, {"/v1/messages", "gpt-6.2-astra"}} {
		got, err := s.SelectRequestGroup(context.Background(), key, tc[1], tc[0])
		require.NoError(t, err)
		require.Equal(t, int64(7), *got.GroupID)
	}
	groups.rows[7].RequirePrivacySet = true
	_, err := s.SelectRequestGroup(context.Background(), key, "gpt-6.2-astra", "/responses")
	require.Equal(t, http.StatusNotFound, infraerrors.Code(err))
	accounts.rows[7][0].Extra = map[string]any{"privacy_mode": PrivacyModeTrainingOff}
	groups.rows[7].RequireOAuthOnly = true
	_, err = s.SelectRequestGroup(context.Background(), key, "gpt-6.2-astra", "/responses")
	require.Equal(t, http.StatusNotFound, infraerrors.Code(err))
}

func TestMultiGroupRoutingUsesChannelRestrictionsWithoutRevealingMappingTargets(t *testing.T) {
	s, key, _, _, _, accounts := routingTestService()
	accounts.rows[7][0].Credentials["model_mapping"] = map[string]any{"account-source": "actual-upstream", "other": "blocked-upstream"}
	ch := &Channel{ID: 2, Status: StatusActive, GroupIDs: []int64{7}, RestrictModels: true, BillingModelSource: BillingModelSourceUpstream,
		ModelMapping: map[string]map[string]string{PlatformOpenAI: {"public-channel-alias": "account-source", "made-up-*": "account-source"}},
		ModelPricing: []ChannelModelPricing{{Platform: PlatformOpenAI, Models: []string{"actual-upstream"}}},
	}
	s.routingChannelRepo = routingTestChannels{byGroup: map[int64]int64{7: 2}, channels: map[int64]*Channel{2: ch}}
	ids, err := s.ListRequestGroupModels(context.Background(), key, "/v1/models")
	require.NoError(t, err)
	for _, id := range []string{"other", "blocked-upstream", "actual-upstream", "made-up-*"} {
		require.NotContains(t, ids, id)
	}
	require.Contains(t, ids, "public-channel-alias")
	got, err := s.SelectRequestGroup(context.Background(), key, "public-channel-alias", "/v1/chat/completions")
	require.NoError(t, err)
	require.Equal(t, int64(7), *got.GroupID)
	_, err = s.SelectRequestGroup(context.Background(), key, "made-up-nothing", "/v1/chat/completions")
	require.Equal(t, http.StatusNotFound, infraerrors.Code(err))
	_, err = s.SelectRequestGroup(context.Background(), key, "other", "/v1/chat/completions")
	require.Equal(t, http.StatusNotFound, infraerrors.Code(err))
}

type routingTestComposite struct {
	CompositeModelRouteRepository
	routes []CompositeModelRoute
}

func (r routingTestComposite) ListByGroup(context.Context, int64, bool) ([]CompositeModelRoute, error) {
	return r.routes, nil
}

func TestMultiGroupRoutingVerifiesCompositeDestinationAndEndpoint(t *testing.T) {
	s, key, _, groups, _, accounts := routingTestService()
	groups.rows[8].Platform = PlatformComposite
	accounts.rows[8] = []Account{keyGroupRoutingTestAccount(80, PlatformGemini, nil)}
	s.routingCompositeRepo = routingTestComposite{routes: []CompositeModelRoute{
		{GroupID: 8, Enabled: true, MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointChatCompletions, PublicModel: "route-alias", TargetPlatform: PlatformGemini, UpstreamModel: "gemini-4-argon"},
		{GroupID: 8, Enabled: true, MatchType: CompositeRouteMatchExact, PublicModel: "wrong-destination", TargetPlatform: PlatformOpenAI, UpstreamModel: "gpt-6.2-astra"},
	}}
	ids, err := s.ListRequestGroupModels(context.Background(), key, "/v1/models")
	require.NoError(t, err)
	require.Contains(t, ids, "route-alias")
	require.NotContains(t, ids, "wrong-destination")
	got, err := s.SelectRequestGroup(context.Background(), key, "route-alias", "/chat/completions")
	require.NoError(t, err)
	require.Equal(t, int64(8), *got.GroupID)
	_, err = s.SelectRequestGroup(context.Background(), key, "route-alias", "/responses")
	require.Equal(t, http.StatusNotFound, infraerrors.Code(err))
	_, err = s.SelectRequestGroup(context.Background(), key, "gemini-arbitrary-suffix", "/chat/completions")
	require.Equal(t, http.StatusNotFound, infraerrors.Code(err))
}

func TestMultiGroupRoutingCannotSelectAnEndpointIncapableAccount(t *testing.T) {
	s, key, _, groups, _, accounts := routingTestService()
	groups.rows[7].AllowLive = true
	_, err := s.SelectRequestGroup(context.Background(), key, "gpt-6.2-astra", "/v1/live")
	require.Equal(t, http.StatusNotFound, infraerrors.Code(err), "an API-key account cannot serve Live")
	accounts.rows[7][0].Type = AccountTypeOAuth
	got, err := s.SelectRequestGroup(context.Background(), key, "gpt-6.2-astra", "/v1/live")
	require.NoError(t, err)
	require.Equal(t, int64(7), *got.GroupID)
	_, err = s.SelectRequestGroup(context.Background(), key, "gpt-6.2-astra", "/v1/embeddings")
	require.Equal(t, http.StatusNotFound, infraerrors.Code(err), "OAuth does not support embeddings")
	groups.rows[7].AllowBatchImageGeneration = true
	groups.rows[7].AllowImageGeneration = true
	_, err = s.SelectRequestGroup(context.Background(), key, "gpt-image-2", "/v1/images/batches")
	require.Equal(t, http.StatusNotFound, infraerrors.Code(err), "batch jobs require a Gemini group")
}

func TestMultiGroupRoutingLeavesLegacySelectionAlone(t *testing.T) {
	for _, ids := range [][]int64{nil, {7}} {
		key := &APIKey{GroupIDs: ids}
		got, err := (&APIKeyService{}).SelectRequestGroup(context.Background(), key, "anything", "/v1/responses")
		require.NoError(t, err)
		require.Same(t, key, got)
	}
}

// A resource created in a secondary group would be polled by task/video/cache
// id, which carries no model and can only resolve the default group. Spending
// there first would leave the work unreadable, so this must fail before the
// upstream is called.
func TestMultiGroupRoutingRejectsStatefulCreateOnSecondary(t *testing.T) {
	s, key, _, groups, _, accounts := routingTestService()
	// gemini-4-argon is served only by group 8, so a real cachedContents create
	// would be billed there and later read on group 7.
	groups.rows[8].ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{"gemini-4-argon"}}
	accounts.rows[8] = append(accounts.rows[8], keyGroupRoutingTestAccount(81, PlatformGemini, map[string]any{"gemini-4-argon": "upstream-4"}))
	got, err := s.SelectRequestGroup(context.Background(), key, "gemini-4-argon", "/v1beta/cachedContents")
	require.Nil(t, got)
	require.Equal(t, http.StatusConflict, infraerrors.Code(err))
	require.Equal(t, "MODEL_REQUIRES_PRIMARY_GROUP", infraerrors.Reason(err))

	// The fence is scoped to resource creation: the same secondary model still
	// routes normally for a plain inference call.
	got, err = s.SelectRequestGroup(context.Background(), key, "gemini-4-argon", "/v1/chat/completions")
	require.NoError(t, err)
	require.Equal(t, int64(8), *got.GroupID)
}

func TestPrimaryBoundResourceCreateClassification(t *testing.T) {
	for _, path := range []string{"/live", "/realtime/calls", "/videos", "/videos/generations", "/videos/edits", "/videos/extensions", "/cachedContents", "/contents/generations/tasks"} {
		require.True(t, primaryBoundResourceCreate(path), path)
	}
	for _, path := range []string{"/messages", "/responses", "/chat/completions", "/embeddings", "/images/generations", "/models", "/videos/abc123", "/cachedContents/abc"} {
		require.False(t, primaryBoundResourceCreate(path), path)
	}
}

// A membership-only edit leaves the owner's grants intact, so rechecking grants
// alone would keep honouring a removed extra group until invalidation lands.
func TestMultiGroupRoutingRejectsStaleCachedSelection(t *testing.T) {
	s, key, _, _, _, _ := routingTestService()
	live, ok := s.apiKeyRepo.(*routingTestKeys)
	require.True(t, ok)
	live.rows[100].GroupIDs = []int64{7} // collapsed to one group behind the cache

	got, err := s.SelectRequestGroup(context.Background(), key, "gpt-6.2-astra", "/v1/responses")
	require.Nil(t, got)
	require.Equal(t, http.StatusServiceUnavailable, infraerrors.Code(err))
	require.Equal(t, "GROUP_ROUTING_STALE", infraerrors.Reason(err))

	_, err = s.ListRequestGroupModels(context.Background(), key, "/v1/models")
	require.Equal(t, "GROUP_ROUTING_STALE", infraerrors.Reason(err))

	// The dropped group is never routed to even though the user still holds it.
	_, err = s.SelectRequestGroup(context.Background(), key, "gemini-4-argon", "/v1/chat/completions")
	require.Equal(t, "GROUP_ROUTING_STALE", infraerrors.Reason(err))

	// A live row that no longer belongs to this credential is refused outright.
	live.rows[100].GroupIDs = []int64{7, 8, 9}
	live.rows[100].UserID = 99
	_, err = s.SelectRequestGroup(context.Background(), key, "gpt-6.2-astra", "/v1/responses")
	require.Equal(t, http.StatusForbidden, infraerrors.Code(err))
}

package service

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrRequestGroupModelNotFound = infraerrors.NotFound("MODEL_NOT_FOUND", "Model is not available for this API key and endpoint")
	ErrRequestGroupAmbiguous     = infraerrors.Conflict("MODEL_GROUP_AMBIGUOUS", "Model matches multiple groups on this API key; use a key with a matching primary group or a single group")
	ErrRequestGroupUnavailable   = infraerrors.ServiceUnavailable("GROUP_ROUTING_UNAVAILABLE", "API key group routing is temporarily unavailable")
	// ErrRequestGroupStale asks the client to retry after the credential's
	// membership moved underneath a cached context. It must never fall back to
	// the cached extras, which is exactly what the cache failed to reflect.
	ErrRequestGroupStale = infraerrors.ServiceUnavailable("GROUP_ROUTING_STALE", "API key group selection has changed; retry the request")
	// ErrRequestGroupRequiresPrimary rejects a resource-creating request that
	// would be billed in a secondary group while every later read of that
	// resource can only resolve the default group.
	ErrRequestGroupRequiresPrimary = infraerrors.Conflict("MODEL_REQUIRES_PRIMARY_GROUP", "This operation creates a resource that can only be read through the key's default group; select the default group first or use a single-group key")
)

// SelectRequestGroup selects one pricing/scheduling boundary, not an ordered
// failover pool. Legacy keys do not incur any additional repository reads.
// endpoint is the inbound URL path, before provider dispatch or model rewriting.
func (s *APIKeyService) SelectRequestGroup(ctx context.Context, key *APIKey, model string, endpoint string) (*APIKey, error) {
	if key == nil {
		return nil, ErrGroupNotAllowed
	}
	if len(key.GroupIDs) <= 1 {
		return key, nil
	}
	ep := newRequestGroupEndpoint(endpoint)
	model = strings.TrimSpace(model)
	ids, err := s.currentMultiGroupSelection(ctx, key)
	if err != nil {
		return nil, err
	}
	if model == "" && !ep.list {
		ids = ids[:1]
	}
	user, groups, err := s.authorizedRequestGroups(ctx, key.UserID, ids, ep)
	if err != nil {
		return nil, err
	}
	// The first authorized selection may stand in for a revoked primary only
	// for discovery, never for a model-free billable request or Codex manifest.
	group := groups[0]
	if model != "" {
		catalog, err := s.loadRequestGroupCatalog(ctx, groups, ep, model, ids[0])
		if err != nil {
			return nil, err
		}
		group, err = selectFromRequestCatalog(catalog, ids[0], model, ep)
		if err != nil {
			return nil, err
		}
		if ep.statefulCreate && group.ID != ids[0] {
			return nil, ErrRequestGroupRequiresPrimary
		}
	}
	selected := *key
	selected.GroupIDs = slices.Clone(ids)
	selected.GroupID = &group.ID
	selected.Group = group
	// Do not carry password/TOTP material from the full UserRepository row
	// into a gateway context, or reuse a cached override for the primary group.
	var u User
	if key.User != nil {
		u = *key.User
	}
	u.ID, u.Status, u.Role = user.ID, user.Status, user.Role
	u.Balance, u.Concurrency, u.RPMLimit = user.Balance, user.Concurrency, user.RPMLimit
	u.AllowedGroups, u.RestrictPublicGroups = slices.Clone(user.AllowedGroups), user.RestrictPublicGroups
	u.UserGroupRPMOverride, u.UserGroupRPMOverrideGroupID = nil, 0
	selected.User = &u
	return &selected, nil
}

// ListRequestGroupModels returns only concrete public model IDs that the same
// selection policy can resolve. The original primary stays GroupIDs[0] even
// when a different group supplied the request-local discovery context.
func (s *APIKeyService) ListRequestGroupModels(ctx context.Context, key *APIKey, endpoint string) ([]string, error) {
	if key == nil || len(key.GroupIDs) <= 1 {
		return nil, ErrGroupNotAllowed
	}
	ep := newRequestGroupEndpoint(endpoint)
	ids, err := s.currentMultiGroupSelection(ctx, key)
	if err != nil {
		return nil, err
	}
	_, groups, err := s.authorizedRequestGroups(ctx, key.UserID, ids, ep)
	if err != nil {
		return nil, err
	}
	catalog, err := s.loadRequestGroupCatalog(ctx, groups, ep, "", ids[0])
	if err != nil {
		return nil, err
	}
	candidates := make(map[string]struct{})
	for _, item := range catalog {
		for id := range item.candidates {
			candidates[id] = struct{}{}
		}
	}
	out := make([]string, 0, len(candidates))
	for id := range candidates {
		if _, err := selectFromRequestCatalog(catalog, ids[0], id, ep); err == nil {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out, nil
}

// currentMultiGroupSelection re-reads the credential's own membership from the
// authoritative row. Fresh grants and group status do not prove what the key
// itself currently carries: an invalidation may still be queued, or a lookup
// that started before eviction may publish an older snapshot. A mismatch is
// retryable and evicts the entry, so the next attempt sees the live row; the
// cached extras are never reused as a fallback.
func (s *APIKeyService) currentMultiGroupSelection(ctx context.Context, key *APIKey) ([]int64, error) {
	if s == nil || s.apiKeyRepo == nil {
		return nil, ErrRequestGroupUnavailable
	}
	live, err := s.apiKeyRepo.GetByID(ctx, key.ID)
	if errors.Is(err, ErrAPIKeyNotFound) {
		return nil, ErrGroupNotAllowed
	}
	if err != nil {
		return nil, ErrRequestGroupUnavailable.WithCause(err)
	}
	if live == nil || live.ID != key.ID || live.UserID != key.UserID || live.Key != key.Key || !live.IsActive() {
		return nil, ErrGroupNotAllowed
	}
	ids := live.SelectedGroupIDs()
	if len(ids) <= 1 || live.GroupID == nil || *live.GroupID != ids[0] {
		s.InvalidateAuthCacheByKey(ctx, key.Key)
		return nil, ErrRequestGroupStale
	}
	return ids, nil
}

func selectFromRequestCatalog(catalog []requestGroupCatalog, primary int64, model string, ep requestGroupEndpoint) (*Group, error) {
	var selected *Group
	matches := 0
	for i := range catalog {
		entry := &catalog[i]
		if !entry.matches(model, ep) {
			continue
		}
		if entry.group.ID == primary {
			return entry.group, nil
		}
		matches++
		selected = entry.group
	}
	switch matches {
	case 0:
		return nil, ErrRequestGroupModelNotFound
	case 1:
		return selected, nil
	default:
		return nil, ErrRequestGroupAmbiguous
	}
}

func (s *APIKeyService) authorizedRequestGroups(ctx context.Context, uid int64, ids []int64, ep requestGroupEndpoint) (*User, []*Group, error) {
	if s == nil || s.userRepo == nil || s.groupRepo == nil || s.userSubRepo == nil {
		return nil, nil, ErrRequestGroupUnavailable
	}
	user, err := s.userRepo.GetByID(ctx, uid)
	if errors.Is(err, ErrUserNotFound) {
		return nil, nil, ErrUserNotActive
	}
	if err != nil {
		return nil, nil, ErrRequestGroupUnavailable.WithCause(err)
	}
	if user == nil || user.ID != uid || !user.IsActive() || user.DeletedAt != nil {
		return nil, nil, ErrUserNotActive
	}
	subs, err := s.userSubRepo.ListActiveByUserID(ctx, uid)
	if err != nil {
		return nil, nil, ErrRequestGroupUnavailable.WithCause(err)
	}
	active := make(map[int64]bool, len(subs))
	now := time.Now()
	for _, sub := range subs {
		if sub.UserID == uid && sub.DeletedAt == nil && !sub.StartsAt.After(now) && sub.IsActive() {
			active[sub.GroupID] = true
		}
	}
	groups := make([]*Group, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		g, err := s.groupRepo.GetByIDLite(ctx, id)
		if errors.Is(err, ErrGroupNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, ErrRequestGroupUnavailable.WithCause(err)
		}
		if g == nil || g.ID != id || !g.IsActive() || !domain.IsGroupPlatform(g.Platform) || !s.canUserBindGroupInternal(user, g, active) {
			continue
		}
		if s.cfg != nil && s.cfg.RunMode == config.RunModeSimple && !IsGroupBindableInSimpleMode(g) {
			continue
		}
		if !ep.admitsGroup(g) {
			continue
		}
		local := *g
		local.Hydrated = true
		local.FallbackGroupID, local.FallbackGroupIDOnInvalidRequest = nil, nil
		groups = append(groups, &local)
	}
	if len(groups) == 0 {
		return nil, nil, ErrGroupNotAllowed
	}
	return user, groups, nil
}

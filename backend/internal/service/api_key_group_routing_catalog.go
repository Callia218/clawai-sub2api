package service

import (
	"context"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/kiro"
)

// All catalog state is private to one request. Only names, never Account rows
// (which contain credentials) or mapping destinations, cross the HTTP boundary.
type requestGroupCatalog struct {
	group      *Group
	accounts   []requestAccountCatalog
	routes     []CompositeModelRoute
	channel    *channelLookup
	candidates map[string]struct{}
}

type requestAccountCatalog struct {
	account Account
	public  map[string]struct{}
}

func concreteCatalogID(id string) bool {
	return id != "" && id == strings.TrimSpace(id) && !strings.Contains(id, "*")
}

// Unlike the scheduler, an unmapped account cannot claim an arbitrary name for
// cross-group dispatch. Use finite provider IDs, its locally synced catalog or
// an explicit account mapping. A wildcard can filter those IDs (or a concrete
// allowlist entry), but cannot manufacture names from caller-controlled input.
func newRequestAccountCatalog(g *Group, a Account) requestAccountCatalog {
	a.PrepareSharedSnapshot() // GetModelMapping memoizes on Account; use a request-local value.
	r := requestAccountCatalog{account: a, public: map[string]struct{}{}}
	mapping := a.GetModelMapping()
	passthrough := a.IsOpenAIPassthroughEnabled() && !a.IsOpenAIPassthroughModelFilterEnabled()
	if passthrough {
		mapping = nil
	}
	source := map[string]struct{}{}
	snapshot := a.GetUpstreamModelMetadataSnapshot()
	if a.IsOllamaCloud() && len(mapping) == 0 {
		for _, id := range a.GetOllamaCloudOutboundModels() {
			source[id] = struct{}{}
		}
	} else if snapshot != nil {
		for id := range snapshot.Models {
			source[id] = struct{}{}
		}
	} else if !g.CodexModelsManifestConfig.Enabled || a.Platform != PlatformOpenAI {
		for _, id := range requestProviderModelIDs(&a) {
			source[id] = struct{}{}
		}
	}
	for id, target := range mapping {
		if strings.TrimSpace(target) != "" {
			source[id] = struct{}{}
		}
	}
	if g.ModelAllowlistEnabled() && len(mapping) > 0 {
		for _, id := range g.ModelAllowlist.Models {
			if mapped, ok := a.ResolveMappedModel(id); ok && strings.TrimSpace(mapped) != "" {
				source[id] = struct{}{}
			}
		}
	}
	for id := range source {
		if !concreteCatalogID(id) {
			continue
		}
		if len(mapping) > 0 {
			if mapped, ok := a.ResolveMappedModel(id); !ok || strings.TrimSpace(mapped) == "" {
				continue
			}
		}
		if !routingAccountSupports(&a, id) {
			continue
		}
		r.public[id] = struct{}{}
		// Anthropic only advertises synthesized [1m] IDs for an account whose
		// mapped target declares sufficient context (same rule as /v1/models).
		if a.Platform == PlatformAnthropic && snapshot != nil && !strings.HasSuffix(strings.ToLower(id), claudeCodeLongContextModelSuffix) {
			routed := g.GetRoutingAccountIDs(id)
			if snapshot.Models[a.GetMappedModel(id)].ContextWindow >= 900_000 && (len(routed) == 0 || slices.Contains(routed, a.ID)) {
				r.public[id+claudeCodeLongContextModelSuffix] = struct{}{}
			}
		}
	}
	return r
}

func requestProviderModelIDs(a *Account) []string {
	switch a.Platform {
	case PlatformDeepseek:
		return deepseekServableModels
	case PlatformOpenAI, PlatformGemini, PlatformAnthropic, PlatformAntigravity, PlatformGrok, PlatformOpenCodeGo, PlatformKiro, PlatformTypeSafe:
		return defaultModelsListCandidateIDs(a.Platform)
	default:
		// In particular, do not inherit admin_group's historical Claude display
		// defaults for unrelated OpenAI-compatible providers.
		if p := a.providerProfile(); p != nil && p.DefaultTestModel != "" {
			return []string{p.DefaultTestModel}
		}
		return nil
	}
}

func routingAccountSupports(a *Account, id string) bool {
	switch {
	case a.IsBedrock():
		_, ok := ResolveBedrockModelID(a, id)
		return ok
	case a.Platform == PlatformAntigravity:
		return mapAntigravityModel(a, id) != ""
	case a.Platform == PlatformKiro:
		model, ok := kiro.MapModel(id)
		if !ok {
			return false
		}
		if len(a.GetModelMapping()) == 0 {
			return true
		}
		target, match := a.ResolveMappedModel(model)
		_, ok = kiro.MapModel(target)
		return match && ok
	case a.Platform == PlatformAnthropic && a.Type != AccountTypeAPIKey:
		id = claude.NormalizeModelID(id)
		if a.Type == AccountTypeServiceAccount {
			id = normalizeVertexAnthropicModelID(id)
		}
	}
	return a.IsModelSupported(id)
}

func (s *APIKeyService) loadRequestGroupCatalog(ctx context.Context, groups []*Group, ep requestGroupEndpoint, requested string, primary int64) ([]requestGroupCatalog, error) {
	if s.routingAccountRepo == nil || s.routingChannelRepo == nil {
		return nil, ErrRequestGroupUnavailable
	}
	result := make([]requestGroupCatalog, 0, len(groups))
	channels := map[int64]*Channel{}
	for _, g := range groups {
		if requested != "" && (!g.ModelAllowlist.Allows(requested) || (g.Platform != PlatformComposite && !ep.admitsModel(g, g.Platform, requested))) {
			continue // No account or channel lookup for a decisively excluded group.
		}
		item := requestGroupCatalog{group: g, candidates: map[string]struct{}{}}
		if g.ModelAllowlistEnabled() {
			for _, id := range g.ModelAllowlist.Models {
				if concreteCatalogID(id) {
					item.candidates[id] = struct{}{}
				}
			}
		}
		platforms := []string{g.Platform}
		switch g.Platform {
		case PlatformComposite:
			if s.routingCompositeRepo == nil {
				return nil, ErrRequestGroupUnavailable
			}
			routes, err := s.routingCompositeRepo.ListByGroup(ctx, g.ID, false)
			if err != nil {
				return nil, ErrRequestGroupUnavailable.WithCause(err)
			}
			for _, route := range routes {
				if !route.Enabled || route.GroupID != g.ID || !domain.IsCompositeMemberPlatform(route.TargetPlatform) {
					continue
				}
				item.routes = append(item.routes, route)
				if route.MatchType == CompositeRouteMatchExact && concreteCatalogID(route.PublicModel) {
					item.candidates[route.PublicModel] = struct{}{}
				}
			}
			platforms = domain.CompositePrecedencePlatformIDs()
		case PlatformGemini, PlatformAnthropic:
			platforms = append(platforms, PlatformAntigravity)
		}
		rows, err := s.routingAccountRepo.ListModelAvailabilityCandidates(ctx, &g.ID, platforms, false)
		if err != nil {
			return nil, ErrRequestGroupUnavailable.WithCause(err)
		}
		for _, a := range rows {
			// The repository ignores transient health by design: an upstream 429
			// must not make a differently priced group into a unique match.
			if !a.IsActive() || !a.Schedulable || !slices.Contains(platforms, a.Platform) {
				continue
			}
			if g.Platform != PlatformComposite && a.Platform != g.Platform && !a.IsMixedSchedulingEnabled() {
				continue
			}
			cat := newRequestAccountCatalog(g, a)
			item.accounts = append(item.accounts, cat)
			for id := range cat.public {
				item.candidates[id] = struct{}{}
			}
		}
		channelID, err := s.routingChannelRepo.GetChannelIDByGroupID(ctx, g.ID)
		if err != nil {
			return nil, ErrRequestGroupUnavailable.WithCause(err)
		}
		if channelID != 0 {
			ch := channels[channelID]
			if ch == nil {
				ch, err = s.routingChannelRepo.GetByID(ctx, channelID)
				if err != nil {
					return nil, ErrRequestGroupUnavailable.WithCause(err)
				}
				if ch == nil || ch.ID != channelID {
					return nil, ErrRequestGroupUnavailable
				}
				channels[channelID] = ch
			}
			if ch.IsActive() {
				if !slices.Contains(ch.GroupIDs, g.ID) {
					return nil, ErrRequestGroupUnavailable
				}
				cache := newEmptyChannelCache()
				expandPricingToCache(cache, ch, g.ID, g.Platform)
				expandMappingToCache(cache, ch, g.ID, g.Platform)
				item.channel = &channelLookup{cache: cache, channel: ch, platform: g.Platform}
				for _, p := range matchingPlatforms(g.Platform) {
					for src, dst := range ch.ModelMapping[p] {
						if concreteCatalogID(src) && strings.TrimSpace(dst) != "" {
							item.candidates[src] = struct{}{}
						}
					}
				}
			}
		}
		if g.Platform == PlatformOpenAI && g.AllowMessagesDispatch {
			for src, dst := range g.MessagesDispatchModelConfig.ExactModelMappings {
				if concreteCatalogID(src) && strings.TrimSpace(dst) != "" {
					item.candidates[src] = struct{}{}
				}
			}
		}
		if requested != "" && g.ID == primary && item.matches(requested, ep) {
			// The validated primary wins every tie, regardless of secondary health.
			return []requestGroupCatalog{item}, nil
		}
		result = append(result, item)
	}
	return result, nil
}

func (item *requestGroupCatalog) matches(model string, ep requestGroupEndpoint) bool {
	if !concreteCatalogID(model) || !item.group.ModelAllowlist.Allows(model) {
		return false
	}
	if ep.nativeGemini {
		model = strings.TrimPrefix(model, "models/")
	}
	// A wildcard channel/composite mapping can select a destination but is
	// not evidence that an arbitrary caller-supplied source name exists.
	if _, ok := item.candidates[model]; !ok {
		p := item.group.Platform
		if p == PlatformComposite {
			p, _ = DetectModelPlatform(model)
		}
		if _, known := item.candidates[canonicalRequestGroupModel(p, model)]; !known {
			return false
		}
	}
	if item.group.Platform != PlatformComposite {
		return item.matchesTarget(model, item.group.Platform, ep, CompositeClaimNone)
	}
	// Discovery includes endpoint-scoped exact routes, but only if they have
	// a target account that can actually serve the rewritten model.
	if ep.discovery && !ep.nativeGemini {
		for _, path := range []string{"/v1/messages", "/v1/responses", "/v1/chat/completions", "/v1/messages/count_tokens", "/v1/embeddings", "/v1/images/generations", "/v1beta/models/x:generateContent", "/v1/systemone", "/v1/videos"} {
			if item.matchesComposite(model, newRequestGroupEndpoint(path)) {
				return true
			}
		}
		return false
	}
	return item.matchesComposite(model, ep)
}

func (item *requestGroupCatalog) matchesComposite(model string, ep requestGroupEndpoint) bool {
	if route, ok := matchCompositeRoute(item.routes, model, ep.compositeEndpoint()); ok {
		target := strings.TrimSpace(route.UpstreamModel)
		if target == "" {
			target = model
		}
		return item.matchesTarget(target, route.TargetPlatform, ep, CompositeClaimNone)
	}
	strongest := CompositeClaimNone
	platforms := make(map[string]struct{})
	for index := range item.accounts {
		account := &item.accounts[index].account
		strength := CompositeAccountClaimStrength(account, model)
		if strength == CompositeClaimNone || strength < strongest {
			continue
		}
		if strength > strongest {
			clear(platforms)
			strongest = strength
		}
		platforms[account.Platform] = struct{}{}
	}
	if strongest == CompositeClaimNone {
		platform, _ := DetectModelPlatform(model)
		return domain.IsCompositeMemberPlatform(platform) && item.matchesTarget(model, platform, ep, CompositeClaimNone)
	}
	for platform := range platforms {
		if item.matchesTarget(model, platform, ep, strongest) {
			return true
		}
	}
	return false
}

func canonicalRequestGroupModel(platform, id string) string {
	// Do not strip arbitrary provider namespaces or reinterpret opaque aliases.
	if strings.Contains(id, "/") {
		return id
	}
	switch platform {
	case PlatformDeepseek:
		return strings.ToLower(normalizeClaudeCodeLongContextModel(id))
	case PlatformOpenAI:
		return NormalizeOpenAICompatRequestedModel(id)
	case PlatformAnthropic:
		return claude.NormalizeModelID(id)
	default:
		return id
	}
}

func (item *requestGroupCatalog) matchesTarget(forward, platform string, ep requestGroupEndpoint, required CompositeClaimStrength) bool {
	g := item.group
	if !ep.admitsModel(g, platform, forward) {
		return false
	}
	mapping := ChannelMappingResult{MappedModel: forward}
	var lk channelLookup
	if item.channel != nil {
		lk = *item.channel
		lk.platform = platform
		mapping = resolveMapping(&lk, g.ID, forward)
		bill := billingModelForRestriction(mapping.BillingModelSource, forward, mapping.MappedModel)
		if bill != "" && checkRestricted(&lk, g.ID, bill) {
			return false
		}
	}
	model := mapping.MappedModel
	for i := range item.accounts {
		r := &item.accounts[i]
		a := &r.account
		if required != CompositeClaimNone && (a.Platform != platform || CompositeAccountClaimStrength(a, forward) < required) {
			continue
		}
		if a.Platform != platform {
			if a.Platform != PlatformAntigravity || !a.IsMixedSchedulingEnabled() || (platform != PlatformGemini && platform != PlatformAnthropic) || (platform == PlatformGemini) != isAntigravityGeminiModel(model) {
				continue
			}
		}
		if g.RequireOAuthOnly && a.Type == AccountTypeAPIKey || g.RequirePrivacySet && !a.IsPrivacySet() {
			continue
		}
		if g.CodexModelsManifestConfig.Enabled && g.Platform == PlatformOpenAI && !slices.Contains(g.CodexModelsManifestConfig.AccountIDs, a.ID) {
			continue
		}
		id := model
		if _, ok := r.public[id]; !ok {
			id = canonicalRequestGroupModel(platform, id)
			if _, ok = r.public[id]; !ok {
				if platform != PlatformOpenAI || !g.AllowMessagesDispatch || (!ep.discovery && ep.path != "/messages" && ep.path != "/messages/count_tokens") {
					continue
				}
				id = g.MessagesDispatchModelConfig.ExactModelMappings[model]
				if _, ok = r.public[id]; !ok || !a.IsModelSupported(model) {
					continue
				}
			}
		}
		// Check the forwarded target too: a harmless-looking alias must not
		// advertise an image model when the group disallows image generation.
		upstream := resolveAccountUpstreamModel(a, id)
		if domain.UsesOpenAIGateway(platform) {
			upstream = resolveOpenAIAccountUpstreamModelForRequest(a, id, ep.path == "/responses/compact")
		}
		if !ep.admitsModel(g, platform, upstream) || !ep.admitsAccount(a, platform, upstream) {
			continue
		}
		if item.channel != nil && mapping.BillingModelSource == BillingModelSourceUpstream && checkRestricted(&lk, g.ID, upstream) {
			continue
		}
		return true
	}
	return false
}

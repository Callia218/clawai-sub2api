package service

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// These are selection constraints; the real handlers still enforce the full
// request-, client-, account- and resource-specific protocol checks.
type requestGroupEndpoint struct {
	path                                             string
	forcedAntigravity, nativeGemini, list, discovery bool
	// statefulCreate marks a POST that creates a resource the client later
	// reads without a model, so the request cannot be moved off the default.
	statefulCreate bool
}

func newRequestGroupEndpoint(raw string) requestGroupEndpoint {
	p := strings.TrimRight(raw, "/")
	ep := requestGroupEndpoint{forcedAntigravity: strings.HasPrefix(p, "/antigravity/")}
	if ep.forcedAntigravity {
		p = strings.TrimPrefix(p, "/antigravity")
	}
	ep.nativeGemini = strings.HasPrefix(p, "/v1beta/")
	// Codex manifests have a separate representation and stay primary-only.
	ep.list = p == "/models" || p == "/v1/models" || p == "/v1beta/models"
	switch {
	case ep.nativeGemini:
		p = strings.TrimPrefix(p, "/v1beta")
	case strings.HasPrefix(p, "/v1/"):
		p = strings.TrimPrefix(p, "/v1")
	case strings.HasPrefix(p, "/backend-api/codex/"):
		p = strings.TrimPrefix(p, "/backend-api/codex")
	}
	ep.path = p
	ep.discovery = ep.list || (strings.HasPrefix(p, "/models/") && (!ep.nativeGemini || !strings.Contains(p, ":")))
	ep.statefulCreate = primaryBoundResourceCreate(p)
	return ep
}

func (ep requestGroupEndpoint) admitsGroup(g *Group) bool {
	if ep.forcedAntigravity {
		return g.Platform == PlatformAntigravity
	}
	if ep.nativeGemini {
		return g.Platform == PlatformGemini || g.Platform == PlatformComposite
	}
	return true
}

func (ep requestGroupEndpoint) compositeEndpoint() string {
	switch {
	case ep.nativeGemini:
		return CompositeRouteEndpointGemini
	case ep.path == "/messages":
		return CompositeRouteEndpointMessages
	case ep.path == "/messages/count_tokens":
		return CompositeRouteEndpointCountTokens
	case ep.path == "/chat/completions":
		return CompositeRouteEndpointChatCompletions
	case ep.path == "/embeddings":
		return CompositeRouteEndpointEmbeddings
	case strings.HasPrefix(ep.path, "/images/"):
		return CompositeRouteEndpointImages
	case ep.path == "/responses", strings.HasPrefix(ep.path, "/responses/"), ep.path == "/alpha/search", ep.path == "/live", ep.path == "/realtime/calls":
		return CompositeRouteEndpointResponses
	default:
		return CompositeRouteEndpointAny
	}
}

func (ep requestGroupEndpoint) admitsModel(g *Group, platform, model string) bool {
	if ep.path == "/images/batches" {
		// Batch jobs have their own flag, independent of synchronous images,
		// and only accept direct Gemini groups (not composite targets).
		return g.Platform == PlatformGemini && g.AllowBatchImageGeneration
	}
	if !g.AllowImageGeneration && (isOpenAIImageGenerationModel(model) || isGeminiImageOutputModel(model)) {
		return false
	}
	if ep.nativeGemini {
		if strings.HasPrefix(ep.path, "/cachedContents") {
			return platform == PlatformGemini
		}
		return platform == PlatformGemini || platform == PlatformAntigravity && (ep.forcedAntigravity || g.Platform == PlatformComposite) && isAntigravityGeminiModel(model)
	}
	if ep.discovery {
		return true
	}
	if ep.path == "/systemone" || platform == PlatformTypeSafe {
		return ep.path == "/systemone" && PlatformSupportsSystemOne(platform)
	}
	switch {
	case ep.path == "/messages" || ep.path == "/messages/count_tokens":
		return platform != PlatformOpenAI || g.AllowMessagesDispatch
	case ep.path == "/live" || ep.path == "/realtime/calls":
		return platform == PlatformOpenAI && g.AllowLive
	case ep.path == "/embeddings" || ep.path == "/alpha/search" || strings.HasSuffix(ep.path, "/contents/generations/tasks"):
		return platform == PlatformOpenAI
	case strings.HasPrefix(ep.path, "/images/generations") || strings.HasPrefix(ep.path, "/images/edits"):
		return g.AllowImageGeneration && (platform == PlatformOpenAI || platform == PlatformGrok)
	case ep.path == "/videos" || strings.HasPrefix(ep.path, "/videos/") || ep.path == "/realtime" || ep.path == "/tts" || ep.path == "/stt" || ep.path == "/web_search" || ep.path == "/x_search" || strings.HasPrefix(ep.path, "/custom-voices"):
		return platform == PlatformGrok
	case ep.path == "/responses/input_tokens":
		return !g.ClaudeCodeOnly && domain.UsesOpenAIGateway(platform)
	case ep.path == "/chat/completions" || ep.path == "/responses" || strings.HasPrefix(ep.path, "/responses/"):
		return !g.ClaudeCodeOnly
	default:
		return false // A new model-bearing endpoint must opt in explicitly.
	}
}

func (ep requestGroupEndpoint) admitsAccount(a *Account, platform, model string) bool {
	if ep.path == "/images/batches" {
		return (a.Type == AccountTypeAPIKey || a.Type == AccountTypeServiceAccount) && a.Platform == PlatformGemini
	}
	if ep.discovery || !domain.UsesOpenAIGateway(platform) {
		// The Gemini Chat Completions handler skips mixed Antigravity accounts.
		return ep.path != "/chat/completions" || platform != PlatformGemini || a.Platform == PlatformGemini
	}
	var cap OpenAIEndpointCapability
	switch {
	case ep.path == "/embeddings":
		cap = OpenAIEndpointCapabilityEmbeddings
	case ep.path == "/alpha/search":
		cap = OpenAIEndpointCapabilityAlphaSearch
	case ep.path == "/live" || ep.path == "/realtime/calls":
		cap = OpenAIEndpointCapabilityLive
	case strings.HasSuffix(ep.path, "/contents/generations/tasks"):
		cap = OpenAIEndpointCapabilitySeedance
	case strings.HasPrefix(ep.path, "/images/"):
		if platform == PlatformGrok {
			return a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityGrokMediaGeneration) && isGrokImageGenerationModel(model)
		}
		if isGeminiCompatibleImageModel(model) {
			return a.SupportsOpenAIImageCapability(OpenAIImagesCapabilityAPIKey)
		}
		return isOpenAIImageGenerationModel(model) && a.SupportsOpenAIImageCapability(OpenAIImagesCapabilityNative)
	case ep.path == "/videos" || strings.HasPrefix(ep.path, "/videos/"):
		cap = OpenAIEndpointCapabilityGrokMediaGeneration
	case ep.path == "/responses/compact":
		return a.AllowsOpenAICompact() && a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityResponses)
	case ep.path == "/messages" || ep.path == "/messages/count_tokens" || ep.path == "/chat/completions" || ep.path == "/responses" || strings.HasPrefix(ep.path, "/responses/"):
		cap = OpenAIEndpointCapabilityChatCompletions
	}
	return a.SupportsOpenAIEndpointCapability(cap)
}

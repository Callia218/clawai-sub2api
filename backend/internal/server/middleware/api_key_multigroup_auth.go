package middleware

import (
	"context"
	"net/http"
	"strings"

	apperrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type requestGroupSelector interface {
	SelectRequestGroup(context.Context, *service.APIKey, string, string) (*service.APIKey, error)
}

// resolveRequestAPIKey runs after credential, IP and user authentication and
// before ANY group-dependent state (including a subscription) enters context.
// The old single-group path intentionally neither reads the body nor queries a
// model catalog. The selected key is private to the request, never a cache edit.
func resolveRequestAPIKey(c *gin.Context, key *service.APIKey, svc requestGroupSelector) (*service.APIKey, bool) {
	if len(key.GroupIDs) <= 1 {
		return key, true
	}
	if isResponsesWebSocketRoute(c) {
		// The client supplies (and can change) its model after the HTTP upgrade.
		// Never pin subsequent turns to an unverified pricing/subscription scope.
		writeGatewayInvalidRequest(c, http.StatusBadRequest, "Multi-group keys require HTTP Responses (streaming is supported); use a single-group key for Responses WebSocket sessions")
		c.Abort()
		return nil, false
	}

	model := groupModelAllowlistModelFromParams(c)
	endpoint := c.Request.URL.Path
	if model == "" && !isStagedFilesUploadRoute(c) {
		switch c.Request.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
			if c.Request.Body != nil && c.Request.Body != http.NoBody {
				candidates, ok := groupModelAllowlistModelsFromBody(c)
				if !ok {
					return nil, false // read error already reported; keep 413/body budget
				}
				for _, candidate := range candidates {
					if model != "" && candidate != model {
						MarkIngressRejected(c, IngressRejectConflictingRequestFields)
						writeGatewayInvalidRequest(c, http.StatusBadRequest, "The request identifies more than one model")
						c.Abort()
						return nil, false
					}
					model = candidate
				}
			}
		case http.MethodGet:
			if strings.HasSuffix(c.FullPath(), "/realtime") {
				model = strings.TrimSpace(c.Query("model"))
			} else if (endpoint == "/v1/models" || endpoint == "/models") && IsCodexModelsRequest(c) {
				// Codex expects its primary group's detailed client manifest, not
				// the generic union returned by the public model-list endpoint.
				endpoint = "/backend-api/codex/models"
			}
		}
	}
	selected, err := svc.SelectRequestGroup(c.Request.Context(), key, model, endpoint)
	if err != nil || selected == nil || selected.Group == nil || selected.GroupID == nil {
		if c.Request.Context().Err() != nil {
			c.AbortWithStatus(statusClientClosedRequest)
			return nil, false
		}
		status, message := http.StatusServiceUnavailable, "Unable to resolve a group for this request"
		if err != nil {
			status = apperrors.Code(err)
			if status < http.StatusInternalServerError {
				message = apperrors.Message(err)
			}
		}
		if status >= 400 && status < 500 {
			service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalModelConfiguration)
			if status == http.StatusForbidden {
				MarkIngressRejected(c, IngressRejectGroupNotAllowed)
			} else {
				MarkIngressRejected(c, IngressRejectModelNotAllowed)
			}
		}
		writeGroupSelectionError(c, status, message)
		c.Abort()
		return nil, false
	}
	SetOpsFallbackAPIKey(c, selected)
	return selected, true
}

func IsCodexModelsRequest(c *gin.Context) bool {
	return c.Query("format") == "codex" || c.Query("client_version") != ""
}

// isMultiGroupDiscovery reports the generic model-list endpoint of a key whose
// catalogue is the union of several groups. The single-group balance and
// subscription gate must not run there: it is chosen from one arbitrary group
// and would reject the whole list even though other selected groups can serve
// requests. Key-level expiry and quota checks still run.
//
// The dedicated Codex manifest (?client_version=) stays on the default group
// and keeps that group's gate, matching its primary-only representation.
func isMultiGroupDiscovery(c *gin.Context, apiKey *service.APIKey) bool {
	if c == nil || c.Request == nil || apiKey == nil || len(apiKey.GroupIDs) <= 1 {
		return false
	}
	if c.Request.Method != http.MethodGet || IsCodexModelsRequest(c) {
		return false
	}
	switch c.Request.URL.Path {
	case "/v1/models", "/models":
		return true
	}
	return false
}

func writeGroupSelectionError(c *gin.Context, status int, message string) {
	path := c.Request.URL.Path
	switch {
	case strings.HasPrefix(path, "/v1beta/") || strings.HasPrefix(path, "/antigravity/v1beta/"):
		GoogleErrorWriter(c, status, message)
	case status == http.StatusConflict || status == http.StatusBadRequest:
		writeGatewayInvalidRequest(c, status, message)
	case strings.Contains(path, "/messages"):
		AnthropicErrorWriter(c, status, message)
	case status == http.StatusNotFound:
		OpenAIErrorWriter(c, status, message)
	default:
		kind := "server_error"
		if status == http.StatusForbidden {
			kind = "permission_error"
		}
		c.JSON(status, gin.H{"error": gin.H{"type": kind, "message": message}})
	}
}

package handler

import (
	"net/http"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/gemini"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// A multi-group discovery result has no single upstream owner. Emit the common
// OpenAI and Anthropic model fields; never serialize a key, account or group.
func (h *GatewayHandler) writeMultiGroupModels(c *gin.Context, key *service.APIKey, google bool) bool {
	if key == nil || len(key.GroupIDs) <= 1 {
		return false
	}
	ids, err := h.apiKeyService.ListRequestGroupModels(c.Request.Context(), key, c.Request.URL.Path)
	if err != nil {
		if google {
			googleError(c, infraerrors.Code(err), infraerrors.Message(err))
		} else {
			writeOpenAIModelsError(c, infraerrors.Code(err), infraerrors.Reason(err), infraerrors.Message(err))
		}
		return true
	}
	if google {
		models := make([]gemini.Model, 0, len(ids))
		for _, id := range ids {
			models = append(models, gemini.FallbackModel(id))
		}
		c.JSON(http.StatusOK, gemini.ModelsListResponse{Models: models})
		return true
	}
	models := make([]gin.H, 0, len(ids))
	for _, id := range ids {
		models = append(models, gin.H{"id": id, "object": "model", "type": "model", "display_name": id, "owned_by": "sub2api", "created": 1704067200, "created_at": "2024-01-01T00:00:00Z"})
	}
	writeModelsListResponse(c, models)
	return true
}

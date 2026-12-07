package admin

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestAdminInvalidScalarAssignmentDoesNotResetUsage(t *testing.T) {
	svc := &failingUpdateGroupService{stubAdminService: newStubAdminService(), err: infraerrors.BadRequest("GROUP_NOT_ACTIVE", "inactive")}
	svc.apiKeys[0].Usage5h = 3
	router := setupAPIKeyHandler(svc)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(`{"group_id":90,"reset_rate_limit_usage":true}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, 3.0, svc.apiKeys[0].Usage5h)
}

func TestAdminScalarKeyEditRejectsGroupIDsBeforeReset(t *testing.T) {
	svc := newStubAdminService()
	svc.apiKeys[0].Usage5h = 3
	router := setupAPIKeyHandler(svc)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(`{"group_ids":[3,2],"reset_rate_limit_usage":true}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, 3.0, svc.apiKeys[0].Usage5h)
}

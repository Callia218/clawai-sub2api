package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type keySelectionHTTPRepo struct {
	service.APIKeyRepository
	key service.APIKey
}

func (r *keySelectionHTTPRepo) Create(_ context.Context, key *service.APIKey) error {
	key.ID = 12
	r.key = *key
	return nil
}
func (r *keySelectionHTTPRepo) GetByID(context.Context, int64) (*service.APIKey, error) {
	copy := r.key
	return &copy, nil
}
func (r *keySelectionHTTPRepo) Update(_ context.Context, key *service.APIKey, _ service.APIKeyUpdateFields) error {
	r.key = *key
	return nil
}

type keySelectionHTTPUser struct{ service.UserRepository }

func (keySelectionHTTPUser) GetByID(_ context.Context, id int64) (*service.User, error) {
	return &service.User{ID: id}, nil
}

type keySelectionHTTPGroup struct{ service.GroupRepository }

func (keySelectionHTTPGroup) GetByIDLite(_ context.Context, id int64) (*service.Group, error) {
	return &service.Group{ID: id, Status: service.StatusActive}, nil
}

func TestKeySelectionManagementRoundTrip(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &keySelectionHTTPRepo{}
	svc := service.NewAPIKeyService(repo, keySelectionHTTPUser{}, keySelectionHTTPGroup{}, nil, nil, nil, &config.Config{})
	h := NewAPIKeyHandler(svc)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42}) })
	router.POST("/keys", h.Create)
	router.PUT("/keys/:id", h.Update)
	for _, tc := range []struct {
		method, url, body string
		wantCode          int
		ids               []int64
		first             string
	}{
		{"POST", "/keys", `{"name":"ordered","group_ids":[6,2]}`, 200, []int64{6, 2}, "6"},
		{"PUT", "/keys/12", `{"name":"rename"}`, 200, []int64{6, 2}, "6"},
		{"PUT", "/keys/12", `{"group_ids":[2,6]}`, 200, []int64{2, 6}, "2"},
		{"PUT", "/keys/12", `{"name":"bad","group_id":6,"group_ids":[2,6]}`, 400, nil, ""},
		{"PUT", "/keys/12", `{"group_ids":null}`, 400, nil, ""},
		{"PUT", "/keys/12", `{"group_id":6}`, 200, []int64{6}, "6"},
		{"PUT", "/keys/12", `{"group_ids":[]}`, 400, nil, ""},
		{"POST", "/keys", `{"name":"not-unbound","group_ids":[]}`, 400, nil, ""},
		{"POST", "/keys", `{"name":"legacy-unbound"}`, 200, []int64{}, "null"},
		{"PUT", "/keys/12", `{"name":"still-unbound"}`, 200, []int64{}, "null"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.url, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		require.Equal(t, tc.wantCode, rec.Code, rec.Body.String())
		if tc.wantCode != http.StatusOK {
			require.Equal(t, "rename", repo.key.Name)
			continue
		}
		var result struct {
			Data struct {
				GroupIDs []int64         `json:"group_ids"`
				GroupID  json.RawMessage `json:"group_id"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		require.Equal(t, tc.ids, result.Data.GroupIDs)
		require.JSONEq(t, tc.first, string(result.Data.GroupID))
	}
}

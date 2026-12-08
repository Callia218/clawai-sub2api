package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMultiGroupModelsNeverFallsBackToPrimaryCatalogOnLookupFailure(t *testing.T) {
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{})
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	primary := int64(7)
	key := &service.APIKey{GroupID: &primary, GroupIDs: []int64{7, 8}, Group: &service.Group{ID: primary, Platform: service.PlatformOpenAI}}
	c.Set(string(middleware.ContextKeyAPIKey), key)

	h.Models(c)

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.NotContains(t, rec.Body.String(), "gpt-")
}

type multiModelsKeys struct {
	service.APIKeyRepository
	key service.APIKey
}

func (repo multiModelsKeys) GetByID(_ context.Context, id int64) (*service.APIKey, error) {
	if repo.key.ID != id {
		return nil, service.ErrAPIKeyNotFound
	}
	return &repo.key, nil
}

type multiModelsUsers struct{ service.UserRepository }

func (multiModelsUsers) GetByID(context.Context, int64) (*service.User, error) {
	return &service.User{ID: 11, Status: service.StatusActive}, nil
}

type multiModelsSubs struct {
	service.UserSubscriptionRepository
}

func (multiModelsSubs) ListActiveByUserID(context.Context, int64) ([]service.UserSubscription, error) {
	return nil, nil
}

type multiModelsChannels struct{ service.ChannelRepository }

func (multiModelsChannels) GetChannelIDByGroupID(context.Context, int64) (int64, error) {
	return 0, nil
}

type multiModelsGroups struct {
	service.GroupRepository
	rows map[int64]*service.Group
}

func (r multiModelsGroups) GetByIDLite(_ context.Context, id int64) (*service.Group, error) {
	return r.rows[id], nil
}

func TestMultiGroupModelsUnionRetrievalAndRevocation(t *testing.T) {
	primary := int64(7)
	groups := multiModelsGroups{rows: map[int64]*service.Group{
		7: {ID: 7, Status: service.StatusActive, Platform: service.PlatformOpenAI, ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{"gpt-6.2-astra"}}},
		8: {ID: 8, Status: service.StatusActive, Platform: service.PlatformGemini, ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{"gemini-4-argon"}}},
	}}
	accounts := &gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{
		7: {{ID: 70, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true}},
		8: {{ID: 80, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true}},
	}}
	key := &service.APIKey{ID: 1, UserID: 11, GroupID: &primary, Group: groups.rows[7], GroupIDs: []int64{7, 8}, Key: "never-serialize-this-key", Status: service.StatusActive}
	h := &GatewayHandler{apiKeyService: service.ProvideAPIKeyService(multiModelsKeys{key: *key}, multiModelsUsers{}, groups, multiModelsSubs{}, nil, nil, nil, nil, nil, accounts, nil, multiModelsChannels{})}
	req := func(model string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(res)
		path := "/v1/models"
		if model != "" {
			path += "/" + model
			c.Params = gin.Params{{Key: "model", Value: model}}
		}
		c.Request = httptest.NewRequest(http.MethodGet, path, nil)
		c.Set(string(middleware.ContextKeyAPIKey), key)
		h.Models(c)
		return res
	}
	list := req("")
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	require.NotContains(t, list.Body.String(), key.Key)
	var got gatewayModelsResponseForTest
	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &got))
	require.Equal(t, "list", got.Object)
	require.Equal(t, []string{"gemini-4-argon", "gpt-6.2-astra"}, modelIDsForTest(got.Data))
	require.Equal(t, "model", got.Data[0].Object)
	one := req("gemini-4-argon")
	require.Equal(t, http.StatusOK, one.Code)
	var entry gatewayModelItemForTest
	require.NoError(t, json.Unmarshal(one.Body.Bytes(), &entry))
	require.Equal(t, got.Data[0], entry)
	groups.rows[8].IsExclusive = true
	require.Equal(t, http.StatusNotFound, req("gemini-4-argon").Code)
	require.NotContains(t, req("").Body.String(), "gemini-4-argon")
}

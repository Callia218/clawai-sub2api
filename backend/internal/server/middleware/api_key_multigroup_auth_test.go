//go:build unit

package middleware

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type groupSelectorFunc func(context.Context, *service.APIKey, string, string) (*service.APIKey, error)

func (fn groupSelectorFunc) SelectRequestGroup(ctx context.Context, key *service.APIKey, model, path string) (*service.APIKey, error) {
	return fn(ctx, key, model, path)
}

func TestMultiGroupRoutingUsesTheModelSourceForEachProtocol(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ method, pattern, url, body, model, endpoint string }{
		{"POST", "/v1/chat/completions", "/v1/chat/completions?model=not-the-body", `{"model":"text-two","stream":true}`, "text-two", "/v1/chat/completions"},
		{"POST", "/v1/live", "/v1/live", `{"session":{"model":"session-model"}}`, "session-model", "/v1/live"},
		{"POST", "/v1beta/models/*modelAction", "/v1beta/models/gemini-two:generateContent", `{"contents":[]}`, "gemini-two", "/v1beta/models/gemini-two:generateContent"},
		{"GET", "/v1/models/:model", "/v1/models/text-two", "", "text-two", "/v1/models/text-two"},
		{"GET", "/v1/realtime", "/v1/realtime?model=voice-two", "", "voice-two", "/v1/realtime"},
		{"GET", "/v1/usage", "/v1/usage?model=ignored", "", "", "/v1/usage"},
		{"GET", "/v1/models", "/v1/models?client_version=1.0", "", "", "/backend-api/codex/models"},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			oldID := int64(1)
			key := &service.APIKey{ID: 11, GroupID: &oldID, GroupIDs: []int64{1, 2}}
			picker := groupSelectorFunc(func(_ context.Context, k *service.APIKey, model, endpoint string) (*service.APIKey, error) {
				require.Equal(t, tc.model, model)
				require.Equal(t, tc.endpoint, endpoint)
				copy := *k
				copy.Group = &service.Group{ID: 2}
				copy.GroupID = &copy.Group.ID
				return &copy, nil
			})
			r := gin.New()
			r.Handle(tc.method, tc.pattern, func(c *gin.Context) {
				picked, ok := resolveRequestAPIKey(c, key, picker)
				require.True(t, ok)
				require.Equal(t, int64(2), *picked.GroupID)
				logged, ok := GetOpsFallbackAPIKey(c)
				require.True(t, ok)
				require.Same(t, picked, logged)
				require.Equal(t, int64(1), *key.GroupID, "cache entry must stay at its original default")
				body, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				require.Equal(t, tc.body, string(body))
				c.Status(204)
			})
			w := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)
			require.Equal(t, 204, w.Code)
		})
	}
}

// A multi-group key must not fall through to the cached default when a current
// group/catalog check cannot be performed. Unchanged single-group keys must
// still work without any additional dependencies.
func TestMultiGroupAuthDoesNotGuessDefault(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tt := range []struct {
		name, route, url string
		google           bool
	}{
		{"chat", "/v1/chat/completions", "/v1/chat/completions", false},
		{"gemini", "/v1beta/models/*modelAction", "/v1beta/models/gemini-test:generateContent", true},
	} {
		for _, multi := range []bool{false, true} {
			name := "single"
			if multi {
				name = "multi"
			}
			t.Run(tt.name+"/"+name, func(t *testing.T) {
				primary := int64(41)
				key := service.APIKey{ID: 11, Key: "fixture-only", UserID: 7, Status: service.StatusActive, GroupID: &primary,
					User:  &service.User{ID: 7, Status: service.StatusActive, Balance: 1},
					Group: &service.Group{ID: primary, Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true},
				}
				if multi {
					key.GroupIDs = []int64{41, 42}
				}
				cfg := &config.Config{RunMode: config.RunModeSimple}
				svc := service.NewAPIKeyService(&stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) { k := key; return &k, nil }}, nil, nil, nil, nil, nil, cfg)
				r := gin.New()
				if tt.google {
					r.Use(APIKeyAuthWithSubscriptionGoogle(svc, nil, cfg))
				} else {
					r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
				}
				called := false
				r.POST(tt.route, func(c *gin.Context) { called = true; c.Status(http.StatusOK) })
				w := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, tt.url, strings.NewReader(`{"model":"example-model"}`))
				req.Header.Set("x-api-key", key.Key)
				req.Header.Set("Content-Type", "application/json")
				r.ServeHTTP(w, req)
				if multi {
					require.False(t, called, "must not forward without checking the effective group")
					require.Equal(t, http.StatusServiceUnavailable, w.Code)
				} else {
					require.True(t, called)
					require.Equal(t, http.StatusOK, w.Code)
				}
			})
		}
	}
}

func TestIsMultiGroupDiscovery(t *testing.T) {
	primary := int64(1)
	multi := &service.APIKey{GroupIDs: []int64{1, 2}}
	legacy := &service.APIKey{GroupID: &primary}
	for _, tc := range []struct {
		name, method, url string
		key               *service.APIKey
		want              bool
	}{
		{"union list", http.MethodGet, "/v1/models", multi, true},
		{"root alias list", http.MethodGet, "/models", multi, true},
		{"legacy key keeps its gate", http.MethodGet, "/v1/models", legacy, false},
		{"codex manifest is primary-only", http.MethodGet, "/v1/models?client_version=1.2", multi, false},
		{"inference request", http.MethodPost, "/v1/messages", multi, false},
		{"single model lookup", http.MethodGet, "/v1/models/gpt-5", multi, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(tc.method, tc.url, nil)
			require.Equal(t, tc.want, isMultiGroupDiscovery(c, tc.key))
		})
	}
}

// The union catalogue must not inherit one arbitrary group's subscription
// window. A legacy key keeps the exact original gate.
func TestMultiGroupDiscoveryIsNotGatedByOneGroupsSubscription(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limit := 1.0
	group := &service.Group{
		ID: 42, Name: "sub", Status: service.StatusActive, Hydrated: true,
		SubscriptionType: service.SubscriptionTypeSubscription, DailyLimitUSD: &limit,
	}
	user := &service.User{ID: 7, Role: service.RoleUser, Status: service.StatusActive, Balance: 10, Concurrency: 3}
	cfg := &config.Config{RunMode: config.RunModeStandard}
	cfg.SubscriptionMaintenance.WorkerCount = 1
	cfg.SubscriptionMaintenance.QueueSize = 1

	for _, multi := range []bool{false, true} {
		name := "legacy"
		if multi {
			name = "multi"
		}
		t.Run(name, func(t *testing.T) {
			key := &service.APIKey{ID: 100, UserID: user.ID, Key: "fixture-only", Status: service.StatusActive,
				GroupID: &group.ID, Group: group, User: user}
			if multi {
				key.GroupIDs = []int64{group.ID, 43}
			}
			repo := &stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) {
				clone := *key
				return &clone, nil
			}}
			svc := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)
			subRepo := &stubUserSubscriptionRepo{getActive: func(context.Context, int64, int64) (*service.UserSubscription, error) {
				return nil, errors.New("no active subscription")
			}}
			subService := service.NewSubscriptionService(nil, subRepo, nil, nil, cfg)
			t.Cleanup(subService.Stop)

			r := gin.New()
			r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, subService, cfg)))
			r.GET("/v1/models", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"object": "list"}) })
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
			req.Header.Set("x-api-key", key.Key)
			r.ServeHTTP(w, req)

			if multi {
				// Routing dependencies are absent in this stub, so the request
				// stops at the selector. The assertion that matters is that it
				// is no longer the single group's subscription gate.
				require.NotEqual(t, http.StatusForbidden, w.Code)
				require.NotContains(t, w.Body.String(), "SUBSCRIPTION_NOT_FOUND")
				return
			}
			require.Equal(t, http.StatusForbidden, w.Code)
			require.Contains(t, w.Body.String(), "SUBSCRIPTION_NOT_FOUND")
		})
	}
}

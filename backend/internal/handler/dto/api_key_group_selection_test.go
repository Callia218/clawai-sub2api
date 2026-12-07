package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyGroupSelectionLegacyAndUnboundJSON(t *testing.T) {
	id := int64(12)
	for _, tc := range []struct {
		name string
		id   *int64
		want string
	}{
		{"legacy", &id, "[12]"}, {"unbound", nil, "[]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(APIKeyFromService(&service.APIKey{GroupID: tc.id}))
			require.NoError(t, err)
			var fields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(body, &fields))
			require.JSONEq(t, tc.want, string(fields["group_ids"]))
		})
	}
}

package definition

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestEnvironmentPathsAcrossHandlersAndChildren(t *testing.T) {
	child := model.Definition{
		Steps: []model.Step{
			{
				Branches: []model.Branch{
					{Steps: []model.Step{{With: map[string]any{"nested": []any{"${env.CHILD}"}}}}},
				},
			},
		},
	}
	d := model.Definition{
		Output: "${env}",
		Steps: []model.Step{
			{Code: &model.JavaScriptCode{Source: "return '${env.LOCAL}'"}},
		},
		SignalHandlers: []model.SignalHandler{
			{Steps: []model.Step{{Then: []model.Step{{Prompt: "Approve ${env.REVIEW.team}?"}}}}},
		},
	}
	req := EnvironmentRequest(d, map[string]model.Definition{"child": child})
	require.Equal(t, []string{"env", "env.CHILD", "env.REVIEW.team"}, req.Paths)
	req.MaxBytes = 1024
	values := map[string]any{"CHILD": nil, "OTHER": true}
	_, err := SnapshotEnvironment(*req, values)
	require.ErrorContains(t, err, "env.REVIEW.team")
	values["REVIEW"] = map[string]any{"team": "Ops"}
	snapshot, err := SnapshotEnvironment(*req, values)
	require.NoError(t, err)
	require.Equal(t, values, snapshot)
	req.MaxBytes = 1
	_, err = SnapshotEnvironment(*req, values)
	require.ErrorContains(t, err, "1 MiB")
	// The empty object must survive the Temporal JSON converter.
	raw, err := json.Marshal(model.RunInput{Env: map[string]any{}})
	require.NoError(t, err)
	require.Contains(t, string(raw), `"env":{}`)
}

func TestEnvironmentHTTPBaseAndPath(t *testing.T) {
	h := model.HTTPRequest{Method: "GET", URL: "${env.BASE}/orders/${input.id}"}
	require.NoError(t, ValidateHTTPTemplate(&h))
	req := EnvironmentRequest(model.Definition{Steps: []model.Step{{HTTP: &h}}}, nil)
	req.MaxBytes = 1024
	for _, bad := range []any{
		false,
		"http://example.com",
		"https://example.com:1234",
		"https://example.com/${input.path}",
	} {
		_, err := SnapshotEnvironment(*req, map[string]any{"BASE": bad})
		require.ErrorContains(t, err, "env.BASE")
	}
	env, err := SnapshotEnvironment(*req, map[string]any{"BASE": "https://orders.example.com/v1"})
	require.NoError(t, err)
	u, err := Resolve(h.URL, Context{Env: env, Input: map[string]any{"id": "A1"}}.Value())
	require.NoError(t, err)
	require.Equal(t, "https://orders.example.com/v1/orders/A1", u)
	require.Error(t, ValidateHTTP(&h))
	h.URL = u.(string)
	require.NoError(t, ValidateHTTP(&h))
	for _, invalid := range []string{
		"${input.base}/orders",
		"${env.BASE}.example.com",
		"https://${env.HOST}/orders",
	} {
		h.URL = invalid
		require.Error(t, ValidateHTTPTemplate(&h))
	}
}

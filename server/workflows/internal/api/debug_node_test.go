package api

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestNodeDoesNotRunNeighbors(t *testing.T) {
	f := newConsumerFixture(t)
	echo := model.Step{
		ID:       "echo",
		Type:     "activity",
		Activity: "runloom.echo",
		With:     map[string]any{"invoice": "${input.id}", "prior": "${steps.start.result}"},
	}
	d := model.Definition{
		ID:            "pay-first",
		Name:          "Pay First",
		SchemaVersion: "1.0",
		Trigger:       model.Trigger{Type: "manual"},
		Steps: []model.Step{
			{
				ID:   "start",
				Type: "http",
				HTTP: &model.HTTPRequest{URL: "https://example.org/pay", Method: "POST"},
			},
			echo,
			{
				ID:   "next",
				Type: "http",
				HTTP: &model.HTTPRequest{URL: "https://example.org/mail", Method: "POST"},
			},
		},
	}
	args := map[string]any{
		"definition": d,
		"node_id":    "echo",
		"input":      map[string]any{"id": 7},
		"steps":      map[string]any{"start": map[string]any{"result": "safe"}},
	}
	var response json.RawMessage
	call := func(code int) {
		transferCall(t, f, "admin", f.team, "POST", "definitions/test-node", args, code, &response)
	}
	call(200)
	require.Contains(t, string(response), `"prior":"safe"`)
	require.Contains(t, string(response), `"invoice":7`)
	args["mode"] = "live"
	call(422)
	args["mode"] = "mocked"
	args["mock"] = map[string]any{"token": "nope"}
	call(422)
	args["node_id"] = "missing"
	call(422)
}

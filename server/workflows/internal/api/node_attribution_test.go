package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestNodeAttributionUsesAuthenticatedAuthorAndSelectedTeam(t *testing.T) {
	f := newConsumerFixture(t)
	d := model.Definition{
		ID:            "order",
		Name:          "Order",
		SchemaVersion: "1.0",
		Steps:         []model.Step{{ID: "save", Type: "wait", Seconds: 10}},
	}
	d.Layout = &model.CanvasLayout{
		Positions: map[string]model.CanvasPoint{},
		Notes: []model.CanvasNote{
			{
				ID:       "tip",
				Title:    "Help",
				Color:    "blue",
				Width:    260,
				Height:   140,
				Position: &model.CanvasPoint{},
			},
		},
	}
	raw, err := json.Marshal(d)
	require.NoError(t, err)
	r := httptest.NewRequest("POST", "/api/v1/studio/definitions", bytes.NewReader(raw))
	r.Header.Set("X-Runloom-Team", f.team)
	r.Header.Set("Authorization", "Bearer admin")
	r.Header.Set("X-Runloom-Actor", "other-person")
	r.Header.Set("X-Runloom-Commit-Message", "Assistant: create workflow draft")
	w := httptest.NewRecorder()
	f.g.ServeHTTP(w, r)
	require.Equal(t, 200, w.Code, w.Body.String())
	var result map[string]store.NodeAttribution
	transferCall(
		t,
		f,
		"admin",
		f.team,
		"GET",
		"definitions/order/node-attribution",
		nil,
		200,
		&result,
	)
	require.Equal(t, "admin", result["@note:tip"].Created.Actor)
	rec := result["save"]
	require.Equal(t, "admin", rec.Created.Actor)
	require.Equal(t, "admin@example.test", rec.Created.Name)
	require.Empty(t, rec.Created.Source)
	require.Nil(t, rec.Updated)
	require.False(t, rec.FirstSeen)
	transferCall(
		t,
		f,
		"admin",
		"unrelated",
		"GET",
		"definitions/order/node-attribution",
		nil,
		403,
		nil,
	)
	transferCall(
		t,
		f,
		"admin",
		f.team,
		"GET",
		"definitions/order/node-attribution?version=1",
		nil,
		404,
		nil,
	)
	transferCall(
		t,
		f,
		"admin",
		f.team,
		"GET",
		"definitions/order/node-attribution?version=-1",
		nil,
		422,
		nil,
	)
}

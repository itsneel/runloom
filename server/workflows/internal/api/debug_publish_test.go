package api

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestPublishChecksBeforeFirstChildWrite(t *testing.T) {
	t.Setenv("RUNLOOM_DEBUG_PUBLISH_POLICY", "required")
	f := newConsumerFixture(t)
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	parent := model.Definition{
		ID:            "pay",
		Name:          "Pay",
		SchemaVersion: "1.0",
		Trigger:       model.Trigger{Type: "manual"},
	}
	for _, id := range []string{"first", "second"} {
		step := model.Step{ID: "echo", Type: "activity", Activity: "runloom.echo"}
		if id == "second" {
			step.With = map[string]any{"value": "${env.NOT_SET}"}
		}
		_, err = tenant.backend.SaveDraft(model.Definition{
			ID: id, Kind: "child", SchemaVersion: "1.0", Name: id, Steps: []model.Step{step},
		})
		require.NoError(t, err)
		parent.Steps = append(
			parent.Steps,
			model.Step{ID: "call-" + id, Type: "subworkflow", DefinitionID: id},
		)
	}
	_, err = tenant.backend.SaveDraft(parent)
	require.NoError(t, err)
	transferCall(
		t,
		f,
		"admin",
		f.team,
		"POST",
		"definitions/pay/publish",
		map[string]any{},
		422,
		nil,
	)
	for _, id := range []string{"first", "second", "pay"} {
		_, err = tenant.backend.Get(id, nil)
		require.Error(t, err)
	}
}

func TestPublishRejectsStaleCheckAndAcceptsFreshReview(t *testing.T) {
	t.Setenv(publishPolicyKey, "required")
	f := newConsumerFixture(t)
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	d, err := tenant.backend.SaveDraft(model.Definition{
		ID:            "payment",
		Name:          "Payment",
		SchemaVersion: "1.0",
		Trigger:       model.Trigger{Type: "manual"},
		Steps:         []model.Step{{ID: "echo", Type: "activity", Activity: "runloom.echo"}},
	})
	require.NoError(t, err)
	var report debugReport
	transferCall(
		t,
		f,
		"admin",
		f.team,
		"POST",
		"definitions/checks",
		debugSnapshot{Definition: d},
		200,
		&report,
	)
	require.Equal(t, "passed", report.Status)
	require.NotEmpty(t, report.Fingerprint)
	publish := func(fp string, code int) {
		r := httptest.NewRequestWithContext(
			t.Context(),
			"POST",
			"/api/v1/studio/definitions/payment/publish",
			nil,
		)
		r.Header.Set("Authorization", "Bearer admin")
		r.Header.Set("X-Runloom-Team", f.team)
		r.Header.Set("X-Runloom-Check-Fingerprint", fp)
		w := httptest.NewRecorder()
		f.g.ServeHTTP(w, r)
		require.Equal(t, code, w.Code, w.Body.String())
	}
	publish("stale", 409)
	publish(report.Fingerprint, 200)
}

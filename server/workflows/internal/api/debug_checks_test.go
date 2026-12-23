package api

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
)

func TestCheckDraftGraphReadOnly(t *testing.T) {
	f := newConsumerFixture(t)
	d := model.Definition{
		ID:            "debug-test",
		Name:          "Pay first",
		SchemaVersion: "1.0",
		Trigger:       model.Trigger{Type: "manual"},
		Steps: []model.Step{
			{
				ID:       "check",
				Type:     "activity",
				Activity: "runloom.echo",
				With:     map[string]any{"value": "${env.NOT_HERE}", "bad": "${input.}"},
			},
			{ID: "child", Type: "subworkflow", DefinitionID: "absent", Version: 2},
			{
				ID:   "call",
				Type: "http",
				HTTP: &model.HTTPRequest{
					URL:    "https://example.org",
					Method: "GET",
					SecretHeaders: map[string]model.SecretHeader{
						"Authorization": {Secret: "UNKNOWN_TOKEN"},
					},
				},
			},
		},
	}
	var report json.RawMessage
	check := func() {
		transferCall(
			t,
			f,
			"admin",
			f.team,
			"POST",
			"definitions/checks",
			map[string]any{"definition": d},
			200,
			&report,
		)
	}
	check()
	codes := []string{
		"missing_variable", "missing_secret", "invalid_expression",
		"invalid_child", "blocked",
	}
	for _, s := range codes {
		require.Contains(t, string(report), s)
	}
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	_, err = tenant.backend.Get(d.ID, nil)
	require.Error(t, err)
	d.Steps = d.Steps[:1]
	d.Steps[0].With = nil
	check()
	require.Contains(t, string(report), `"status":"passed"`)
	require.Contains(t, string(report), "fingerprint")
}

func TestCheckDraftPrivateCredential(t *testing.T) {
	t.Setenv(privatehttp.HostsKey, `["orders.internal.example"]`)
	f := newConsumerFixture(t)
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	tenant.server.temporal = nil
	require.NoError(t, tenant.server.modules.Projects.SetEnvironmentCredential(
		t.Context(), "ORDERS", "https://orders.internal.example",
		privatehttp.Credential{Method: "bearer", Secret: "missing-orders-token"},
	))
	d := model.Definition{
		ID: "check-orders", Name: "Orders", SchemaVersion: "1.0",
		Trigger: model.Trigger{Type: "manual"},
		Steps: []model.Step{
			{ID: "orders", Type: "http", HTTP: &model.HTTPRequest{
				URL: "${env.ORDERS}/list", Method: "GET",
			}},
			{ID: "conflict", Type: "http", HTTP: &model.HTTPRequest{
				URL: "${env.ORDERS}/lookup", Method: "GET",
				SecretHeaders: map[string]model.SecretHeader{
					"Authorization": {Secret: "other-token"},
				},
			}},
		},
	}
	var report debugReport
	transferCall(t, f, "admin", f.team, "POST", "definitions/checks",
		map[string]any{"definition": d}, 200, &report)
	codes := map[string]string{}
	for _, issue := range report.Diagnostics {
		codes[issue.Code+"/"+issue.NodePath] = issue.Message
	}
	require.Contains(t, codes, "private_auth_conflict/conflict")
	require.Contains(t, codes, "missing_secret/orders")
}

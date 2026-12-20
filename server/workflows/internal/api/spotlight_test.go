package api

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/consumer"
	"github.com/itsneel/runloom/workflows/internal/dbnode"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestStudioSpotlightMetadataAndScope(t *testing.T) {
	t.Setenv("RUNLOOM_SENSITIVE_RUN_ROLES", "admin")
	f := newConsumerFixture(t)
	ctx := t.Context()
	verifier, ok := f.g.Verifier.(testVerifier)
	require.True(t, ok)
	admin := verifier["admin"]
	for _, role := range []string{"editor", "viewer"} {
		u := access.User{ID: role, Email: role + "@example.test"}
		verifier[role] = u
		_, err := f.directory.Bind(ctx, u)
		require.NoError(t, err)
		require.NoError(t, f.directory.SetMember(ctx, admin, f.org, "", u.Email, "member", false))
		require.NoError(t, f.directory.SetMember(ctx, admin, f.org, f.team, u.Email, role, false))
	}
	tenant, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	require.NoError(
		t,
		tenant.backend.SetEnvironmentVariable(ctx, "INVOICE_URL", "never-expose", true),
	)
	require.NoError(t, f.directory.UpdateModule(ctx, "secrets", func(s *access.State) error {
		s.Secrets = map[string]access.StoredSecret{
			"one": {TeamID: f.team, Name: "BILLING_TOKEN", Ciphertext: "never-expose"},
			"two": {TeamID: "other", Name: "never-expose"},
		}
		s.Connections = map[string]access.StoredConnection{
			"one": {
				TeamID: f.team,
				Connection: dbnode.Connection{
					ID:       "ledger",
					Name:     "Ledger",
					Provider: "postgres",
					Host:     "never-expose",
				},
			},
		}
		return nil
	}))
	require.NoError(t, f.directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
		s.ServiceAccounts = map[string]consumer.Account{
			"test": {
				TeamID:   f.team,
				ClientID: "app-client",
				Policy:   consumer.Policy{Name: "Billing app"},
				Subject:  "never-expose",
			},
		}
		return nil
	}))
	_, err = tenant.backend.SaveDraft(
		model.Definition{
			ID:            "main",
			Name:          "Payments",
			SchemaVersion: "1.0",
			Steps: []model.Step{
				{
					ID:   "check",
					Type: "condition",
					Then: []model.Step{
						{
							ID:     "review",
							Name:   "Review invoice",
							Type:   "approval",
							Prompt: "never-expose",
						},
					},
				},
			},
			SignalHandlers: []model.SignalHandler{
				{
					ID:         "check-status",
					SignalName: "payment",
					Steps:      []model.Step{{ID: "confirm", Type: "wait", Seconds: 1}},
				},
			},
		},
	)
	require.NoError(t, err)
	results := func(role, path string) string {
		var raw json.RawMessage
		transferCall(t, f, role, f.team, "GET", "spotlight"+path, nil, 200, &raw)
		require.NotContains(t, string(raw), "never-expose")
		return string(raw)
	}
	all := results("admin", "")
	for _, name := range []string{
		"Review invoice", "@handler:check-status", "confirm",
		"INVOICE_URL", "BILLING_TOKEN", "Ledger", "app-client",
	} {
		require.Contains(t, all, name)
	}
	require.NotContains(t, all, `"id":"echo","name":"","detail":"activity","workflow":"main"`)
	editor := results("editor", "")
	require.Contains(t, editor, "BILLING_TOKEN")
	require.NotContains(t, editor, "app-client")
	viewer := results("viewer", "")
	for _, hidden := range []string{"INVOICE_URL", "BILLING_TOKEN", "Ledger", "app-client"} {
		require.NotContains(t, viewer, hidden)
	}
	require.Contains(t, viewer, "Review invoice")
	require.JSONEq(t, `{"items":[]}`, results("viewer", "?scope=schedules"))
	transferCall(t, f, "admin", "unrelated", "GET", "spotlight", nil, 403, nil)
	transferCall(t, f, "viewer", f.team, "GET", "spotlight?scope=invalid", nil, 400, nil)
	_, err = tenant.backend.RecordRunStart(
		store.RunRecord{
			WorkflowID:     "invoice-round",
			TemporalRunID:  "execution-123",
			DefinitionID:   "main",
			TemporalStatus: "failed",
			Tags:           []string{"invoice-123"},
			Input:          map[string]any{"secret": "never-expose"},
			CreatedAt:      "2026-12-18T12:00:00Z",
		},
	)
	require.NoError(t, err)
	require.Contains(
		t,
		results(
			"viewer",
			"?scope=runs&status=failed&custom_tag=invoice-123"+
				"&from=2026-12-18&to=2026-12-18&search=execution-123",
		),
		"invoice-round",
	)
	require.Contains(t, results("viewer", "?scope=runs&search=INVOICE-123"), "invoice-round")
	require.Contains(
		t,
		results("viewer", "?scope=recent&workflow_id=removed&workflow_id=invoice-round"),
		"invoice-123",
	)
	transferCall(t, f, "viewer", f.team, "GET", "spotlight?scope=recent", nil, 400, nil)
	require.NotContains(t, results("editor", "?scope=runs&status=completed"), "invoice-round")
}

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/mcp"
)

type mcpBearer string

func (b mcpBearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func TestMCPClientAuthoring(t *testing.T) {
	f := newConsumerFixture(t)
	policy := mcp.Identity{
		Actor: "admin",
		Team:  f.team,
		Org:   f.org,
		Role:  "admin",
		Name:  "Editor",
		ID:    "dev",
		Permissions: []string{
			"drafts:read",
			"drafts:write",
			"drafts:test",
			"workflows:publish",
			"variables:create",
			"variables:read",
			"runs:start",
			"runs:read",
			"workflows:read",
		},
	}
	f.g.EnableMCP(func(_ context.Context, token string) (mcp.Identity, error) {
		if token != "rlmcp_test" {
			return mcp.Identity{}, mcp.ErrUnauthorized
		}
		return policy, nil
	})
	srv := httptest.NewServer(f.g)
	defer srv.Close()
	transport := &sdk.StreamableClientTransport{
		Endpoint:   srv.URL + "/api/v1/mcp",
		HTTPClient: &http.Client{Transport: mcpBearer("rlmcp_test")},
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "integration-test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), transport, nil)
	require.NoError(t, err)
	defer session.Close()
	tools, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Greater(t, len(tools.Tools), 25)
	call := func(name string, args map[string]any, fail bool) string {
		t.Helper()
		r, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: args})
		require.NoError(t, err)
		require.NotEmpty(t, r.Content)
		msg := r.Content[0].(*sdk.TextContent).Text
		require.Equal(t, fail, r.IsError, msg)
		return msg
	}
	require.Contains(
		t,
		call("get_node_definition", map[string]any{"type": "approval"}, false),
		"prompt",
	)
	require.Contains(t, call("list_node_types", nil, false), "subworkflow")
	body := map[string]any{
		"schema_version": "1.0",
		"name":           "Approval draft",
		"kind":           "main",
		"steps":          []any{map[string]any{"id": "finish", "type": "end"}},
	}
	note := map[string]any{
		"id":       "tip",
		"title":    "Review",
		"color":    "mint",
		"pin":      "finish",
		"position": map[string]int{"x": 0, "y": -170},
		"width":    250,
		"height":   120,
	}
	body["layout"] = map[string]any{
		"positions": map[string]any{},
		"notes":     []any{note},
		"sections": []any{
			map[string]any{
				"id":      "group",
				"title":   "Done",
				"members": []string{"finish"},
				"color":   "blue",
			},
		},
	}
	args := map[string]any{"project": "default", "definition": body}
	var draft reviewedDraft
	require.NoError(t, json.Unmarshal([]byte(call("create_draft", args, false)), &draft))
	require.NotNil(t, draft.Definition.Layout)
	require.Equal(t, "Review", draft.Definition.Layout.Notes[0].Title)
	require.Equal(t, []string{"finish"}, draft.Definition.Layout.Sections[0].Members)
	note["title"] = "Review updated"
	id, rev := draft.Definition.ID, draft.Revision
	require.NotEmpty(t, id)
	require.NotEmpty(t, rev)
	edits := map[string]any{"workflow": "Approval draft", "revision": rev, "definition": body}
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	lock := uuid.NewString()
	_, err = tenant.backend.ChangeEditLock(t.Context(), id, "admin", "Studio", lock, "acquire")
	require.NoError(t, err)
	call("save_draft", edits, true)
	_, err = tenant.backend.ChangeEditLock(t.Context(), id, "admin", "Studio", lock, "release")
	require.NoError(t, err)
	body["name"] = "Edited"
	require.NoError(t, json.Unmarshal([]byte(call("save_draft", edits, false)), &draft))
	require.NotEqual(t, rev, draft.Revision)
	require.Equal(t, "Review updated", draft.Definition.Layout.Notes[0].Title)
	args = map[string]any{"workflow": id, "revision": rev}
	require.Contains(t, call("publish_draft", args, true), "revision")
	args["revision"] = draft.Revision
	var tested struct {
		WorkflowID string `json:"workflow_id"`
		RunID      string `json:"run_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(call("test_draft", args, false)), &tested))
	require.NotEmpty(t, tested.WorkflowID)
	require.Equal(t, documentedRun{}.GetRunID(), tested.RunID)
	require.Contains(
		t,
		call("get_run", map[string]any{"run": tested.WorkflowID}, false),
		`"run_id":"`+tested.RunID+`"`,
	)
	call("publish_draft", args, false)
	call("publish_draft", args, true)
	call("list_published", nil, false)
	start := map[string]any{
		"workflow":        id,
		"version":         1,
		"idempotency_key": "integration-retry",
		"input":           map[string]any{},
	}
	before := f.c.starts
	started := call("start_run", start, false)
	require.Contains(t, started, `"run_id":"`+documentedRun{}.GetRunID()+`"`)
	require.JSONEq(t, started, call("start_run", start, false))
	require.Equal(t, before+1, f.c.starts)
	require.NoError(t, tenant.backend.RetirePublished(t.Context(), id, 1))
	edits["workflow"] = id
	edits["revision"] = draft.Revision
	call("save_draft", edits, true)
	call("publish_draft", args, true)
	call("get_draft", map[string]any{"workflow": id}, false)
	v := map[string]any{"name": "ORDERS", "value": map[string]any{"url": "https://example.test"}}
	call("create_variable", v, false)
	call("create_variable", v, true)
	require.Contains(t, call("list_variables", nil, false), "ORDERS")
	call("delete_variable", map[string]any{"name": "ORDERS"}, true)
	events, err := tenant.backend.ListAudit("", "", 1000)
	require.NoError(t, err)
	raw, err := json.Marshal(events)
	require.NoError(t, err)
	require.Contains(t, string(raw), "mcp.denied")
	require.NotContains(t, string(raw), "integration-retry")
}

func TestMCPRejectsOrdinaryAndMalformedBearer(t *testing.T) {
	f := newConsumerFixture(t)
	f.g.EnableMCP(func(context.Context, string) (mcp.Identity, error) {
		t.Fatal("unexpected introspection")
		return mcp.Identity{}, nil
	})
	for _, h := range []string{"", "Bearer admin", "rlmcp_raw"} {
		r := httptest.NewRequest("POST", "/api/v1/mcp", nil)
		r.Header.Set("Authorization", h)
		w := httptest.NewRecorder()
		f.g.ServeHTTP(w, r)
		require.Equal(t, 401, w.Code)
	}
}

func TestMCPMachineProjectAndExecutionGrants(t *testing.T) {
	f := newConsumerFixture(t)
	account := f.mcpAccount()
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	project, err := tenant.backend.CreateProject(t.Context(), "Sandbox")
	require.NoError(t, err)
	id := mcp.Identity{
		ID:         "automation",
		Name:       "Automation",
		Client:     account.ClientID,
		Actor:      "service-account:" + account.ClientID,
		Role:       "admin",
		Org:        f.org,
		Team:       f.team,
		Project:    project.ID,
		Generation: account.Generation,
		Scopes:     account.Scopes,
		Permissions: []string{
			"drafts:read",
			"drafts:write",
			"workflows:read",
			"runs:start",
			"runs:read",
			"secrets:create",
			"secrets:read",
		},
	}
	call := func(name, permission string, a mcp.Arguments) (any, error) {
		return f.g.callMCP(t.Context(), id, mcp.Tool{Name: name, Permission: permission}, a)
	}
	_, err = call("get_draft", "drafts:read", mcp.Arguments{Workflow: "main"})
	require.Error(t, err)
	body := json.RawMessage(
		`{"schema_version":"1.0","kind":"main","name":"Sample","steps":[{"id":"done",` +
			`"type":"end"}]}`,
	)
	_, err = call(
		"create_draft",
		"drafts:write",
		mcp.Arguments{Project: "default", Definition: body},
	)
	require.Error(t, err)
	value, err := call(
		"create_draft",
		"drafts:write",
		mcp.Arguments{Project: "Sandbox", Definition: body},
	)
	require.NoError(t, err)
	draft := value.(reviewedDraft)
	for _, change := range []struct{ name, node string }{
		{"add_node", `{"id":"review","type":"approval","prompt":"Review?"}`},
		{"update_node", `{"id":"review","type":"approval","prompt":"Approve?"}`},
		{"remove_node", ""},
	} {
		anchor := "review"
		if change.name == "add_node" {
			anchor = ""
		}
		value, err = call(
			change.name,
			"drafts:write",
			mcp.Arguments{
				Workflow: draft.Definition.ID,
				Revision: draft.Revision,
				NodeID:   anchor,
				Node:     json.RawMessage(change.node),
			},
		)
		require.NoError(t, err)
		draft = value.(reviewedDraft)
	}
	require.Len(t, draft.Definition.Steps, 1)
	// Existing MCP-only connections must not gain execution rights on upgrade.
	_, err = call("list_published", "workflows:read", mcp.Arguments{})
	require.ErrorIs(t, err, access.ErrForbidden)
	id.Dedicated = true
	value, err = call("list_published", "workflows:read", mcp.Arguments{})
	require.NoError(t, err)
	require.Contains(t, string(value.(json.RawMessage)), "main")
	args := mcp.Arguments{
		Workflow: "main",
		Version:  2,
		Key:      "service-account-start",
		Input:    json.RawMessage(`{"name":"example"}`),
	}
	_, err = call("start_run", "runs:start", args)
	require.Error(t, err)
	args.Version = 1
	value, err = call("start_run", "runs:start", args)
	require.NoError(t, err)
	var started struct {
		ID    string `json:"id"`
		RunID string `json:"run_id"`
	}
	require.NoError(t, json.Unmarshal(value.(json.RawMessage), &started))
	require.NotEmpty(t, started.ID)
	require.Equal(t, documentedRun{}.GetRunID(), started.RunID)
	for _, tool := range []string{"list_runs", "get_run"} {
		args := mcp.Arguments{}
		if tool == "get_run" {
			args.Run = started.ID
		}
		result, err := call(tool, "runs:read", args)
		require.NoError(t, err)
		require.Contains(t, string(result.(json.RawMessage)), `"run_id":"`+started.RunID+`"`)
	}
	account.AllWorkflows = true
	require.Equal(
		t,
		200,
		f.call("PUT", f.adminPath()+"/"+account.ClientID, "admin", "", account.Policy).Code,
	)
	_, err = tenant.backend.Publish(draft.Definition.ID)
	require.NoError(t, err)
	args.Workflow, args.Key = draft.Definition.Name, "all-workflows-mcp-start"
	_, err = call("start_run", "runs:start", args)
	require.NoError(t, err)
	id.Permissions = []string{"runs:read", "secrets:create", "secrets:read"}
	_, err = call("start_run", "runs:start", args)
	require.Error(t, err)
	keyFile := filepath.Join(t.TempDir(), "vault-key")
	require.NoError(t, os.WriteFile(keyFile, make([]byte, 32), 0o600))
	f.g.Secrets, err = access.NewSecretVault(f.directory, keyFile)
	require.NoError(t, err)
	secret := mcp.Arguments{
		Name:  "demo-secret",
		Value: json.RawMessage(`"synthetic-private-value"`),
	}
	_, err = call("create_secret", "secrets:create", secret)
	require.NoError(t, err)
	_, err = call("create_secret", "secrets:create", secret)
	require.Error(t, err)
	value, err = call("list_secrets", "secrets:read", mcp.Arguments{})
	require.NoError(t, err)
	require.Contains(t, string(value.(json.RawMessage)), secret.Name)
	require.NotContains(t, string(value.(json.RawMessage)), "synthetic-private-value")
	events, err := tenant.backend.ListAudit("", "", 1000)
	require.NoError(t, err)
	raw, err := json.Marshal(events)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "synthetic-private-value")
}

func TestMCPDuplicatePreviewAndApply(t *testing.T) {
	f := newConsumerFixture(t)
	id := mcp.Identity{
		ID:          "editor",
		Name:        "Editor",
		Actor:       "admin",
		Team:        f.team,
		Org:         f.org,
		Role:        "editor",
		Permissions: []string{"drafts:write", "drafts:read"},
	}
	b := map[string]any{
		"mode":               "duplicate",
		"destination_action": "create",
		"project":            "General",
		"source_id":          "main",
		"version":            1,
		"name":               "Independent copy",
	}
	transfer := func(tool string) (json.RawMessage, error) {
		raw, err := json.Marshal(b)
		require.NoError(t, err)
		v, err := f.g.callMCP(
			t.Context(),
			id,
			mcp.Tool{Name: tool, Permission: "drafts:write"},
			mcp.Arguments{Transfer: raw},
		)
		if err != nil {
			return nil, err
		}
		return v.(json.RawMessage), nil
	}
	preview, err := transfer("preview_transfer")
	require.NoError(t, err)
	var result struct {
		Proposed struct{ ID string }
		Expected string
	}
	require.NoError(t, json.Unmarshal(preview, &result))
	require.NotEmpty(t, result.Proposed.ID)
	require.NotEmpty(t, result.Expected)
	b["id"] = result.Proposed.ID
	b["expected"] = result.Expected
	_, err = transfer("apply_transfer")
	require.NoError(t, err)
	b["team"] = "another-team"
	_, err = transfer("preview_transfer")
	require.ErrorIs(t, err, access.ErrForbidden)
}

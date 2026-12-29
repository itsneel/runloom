package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/mcp"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestMCPTeamRunReads(t *testing.T) {
	t.Setenv("RUNLOOM_SENSITIVE_RUN_ROLES", "admin")
	f := newConsumerFixture(t)
	ctx := t.Context()
	team, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	other, err := f.g.tenant(ctx, "22222222-2222-4222-8222-222222222222")
	require.NoError(t, err)
	project, err := team.backend.CreateProject(ctx, "Sandbox")
	require.NoError(t, err)
	require.NoError(t, team.backend.AssignProject(ctx, "child", project.ID))
	// Seed runs outside this connection's consumer ledger, including a draft
	// belonging to a different author and a run in a different team.
	seed := func(b store.Backend, run, definition, date string, version int) {
		t.Helper()
		rec := store.RunRecord{
			WorkflowID:        run,
			DefinitionID:      definition,
			DefinitionVersion: version,
			TemporalStatus:    "completed",
			TriggerType:       "manual",
			CreatedAt:         date + "T00:00:00Z",
			Input:             map[string]any{"value": "private-input"},
		}
		if version == 0 {
			rec.TemporalRunID = documentedRun{}.GetRunID()
			rec.TriggerType = "draft_test"
			rec.MCPTestOwner = "another-author"
		}
		_, err := b.RecordRunStart(rec)
		require.NoError(t, err)
		f.c.mu.Lock()
		f.c.runs[run] = enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED
		f.c.mu.Unlock()
	}
	seed(team.backend, "earlier", "main", "2026-01-01", 1)
	seed(team.backend, "draft", "main", "2026-01-02", 0)
	seed(team.backend, "sandbox", "child", "2026-01-03", 1)
	seed(other.backend, "unrelated", "main", "2026-01-04", 1)
	editor := mcp.Identity{
		ID:          "personal",
		Role:        "editor",
		Actor:       "editor",
		Org:         f.org,
		Team:        f.team,
		Project:     store.DefaultProjectID,
		Permissions: []string{"runs:read"},
	}
	call := func(id mcp.Identity, tool string, args mcp.Arguments) (string, error) {
		v, err := f.g.callMCP(ctx, id, mcp.Tool{Name: tool, Permission: "runs:read"}, args)
		if err != nil {
			return "", err
		}
		raw, err := json.Marshal(v)
		return string(raw), err
	}
	t.Run("editor over MCP", func(t *testing.T) {
		f.g.EnableMCP(func(context.Context, string) (mcp.Identity, error) { return editor, nil })
		srv := httptest.NewServer(f.g)
		defer srv.Close()
		client := sdk.NewClient(&sdk.Implementation{Name: "editor-test", Version: "1"}, nil)
		session, err := client.Connect(
			ctx,
			&sdk.StreamableClientTransport{
				Endpoint:   srv.URL + "/api/v1/mcp",
				HTTPClient: &http.Client{Transport: mcpBearer("rlmcp_editor")},
			},
			nil,
		)
		require.NoError(t, err)
		defer session.Close()
		invoke := func(tool string, args map[string]any, denied bool) string {
			t.Helper()
			res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: args})
			require.NoError(t, err)
			require.NotEmpty(t, res.Content)
			body := res.Content[0].(*sdk.TextContent).Text
			require.Equal(t, denied, res.IsError, body)
			return body
		}
		list := invoke("list_runs", nil, false)
		require.Contains(t, list, "draft")
		require.NotContains(t, list, "sandbox")
		require.Contains(t, list, documentedRun{}.GetRunID())
		details := invoke("get_run", map[string]any{"run": "draft"}, false)
		require.Contains(t, details, `"public":"ok"`)
		require.Contains(t, details, `"run_id":"`+documentedRun{}.GetRunID()+`"`)
		invoke("cancel_run", map[string]any{"run": "draft"}, true)
	})
	t.Run("personal details", func(t *testing.T) {
		for _, role := range []string{"admin", "editor"} {
			id := editor
			id.Role = role
			for _, run := range []string{"draft", "earlier"} {
				raw, err := call(id, "get_run", mcp.Arguments{Run: run})
				require.NoError(t, err)
				require.Contains(t, raw, `"public":"ok"`)
			}
			_, err = call(id, "get_run", mcp.Arguments{Run: "sandbox"})
			require.ErrorIs(t, err, access.ErrForbidden)
			_, err = call(id, "get_run", mcp.Arguments{Run: "unrelated"})
			require.ErrorIs(t, err, store.ErrNotFound)
		}
	})
	t.Run("personal history", func(t *testing.T) {
		raw, err := call(editor, "list_runs", mcp.Arguments{Limit: 1})
		require.NoError(t, err)
		require.JSONEq(
			t,
			`{"items":[{"id":"draft","run_id":"22222222-2222-4222-8222-222222222222",`+
				`"definition_id":"main","status":"completed","version":0,`+
				`"created_at":"2026-01-02T00:00:00Z"}],"next_cursor":"1"}`,
			raw,
		)
		raw, err = call(editor, "list_runs", mcp.Arguments{After: "1", Limit: 1})
		require.NoError(t, err)
		require.JSONEq(
			t,
			`{"items":[{"id":"earlier","definition_id":"main","status":"completed",`+
				`"version":1,"created_at":"2026-01-01T00:00:00Z"}],"next_cursor":""}`,
			raw,
		)
		id := editor
		id.Project = ""
		raw, err = call(id, "list_runs", mcp.Arguments{})
		require.NoError(t, err)
		require.Contains(t, raw, "sandbox")
		require.Contains(t, raw, "draft")
		require.NotContains(t, raw, "unrelated")
		require.NotContains(t, raw, "private-input")
		id.Project = project.ID
		raw, err = call(id, "list_runs", mcp.Arguments{})
		require.NoError(t, err)
		require.Contains(t, raw, "sandbox")
		require.NotContains(t, raw, "draft")
		for _, args := range []mcp.Arguments{
			{After: "invalid"},
			{After: "-1"},
			{After: "1000001"},
			{Limit: 101},
		} {
			_, err = call(id, "list_runs", args)
			require.Error(t, err)
		}
	})
	t.Run("restricted identities", func(t *testing.T) {
		for _, name := range []string{"get_run", "list_runs"} {
			args := mcp.Arguments{Run: "earlier"}
			id := editor
			id.Role = "viewer"
			_, err := call(id, name, args)
			require.ErrorIs(t, err, access.ErrForbidden)
			id = editor
			id.Permissions = nil
			_, err = call(id, name, args)
			require.ErrorIs(t, err, access.ErrForbidden)
		}
		account := f.mcpAccount()
		id := editor
		id.Dedicated = true
		id.Client, id.Actor, id.Scopes, id.Generation = account.ClientID, "service-account:"+
			account.ClientID, account.Scopes, account.Generation
		raw, err := call(id, "list_runs", mcp.Arguments{})
		require.NoError(t, err)
		require.JSONEq(t, `{"items":[],"next_cursor":""}`, raw)
		_, err = call(id, "get_run", mcp.Arguments{Run: "earlier"})
		require.Error(t, err)
	})
}

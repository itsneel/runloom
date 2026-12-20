package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/authoring"
	"github.com/itsneel/runloom/workflows/internal/filenode"
	"github.com/itsneel/runloom/workflows/internal/mcp"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

// Seed installation-specific identifiers. The MCP client only receives the server URL.
func reviewAuthoringServer(t *testing.T) *httptest.Server {
	t.Helper()
	f := newConsumerFixture(t)
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	project, err := tenant.backend.CreateProject(t.Context(), "Invoices")
	require.NoError(t, err)
	group := "finance-" + uuid.NewString()
	require.NoError(t, f.directory.Update(t.Context(), func(s *access.State) error {
		org := s.Orgs[f.org]
		team := org.Teams[f.team]
		team.ReviewGroups = map[string]access.ReviewGroup{
			"retired":    {ID: "retired", Archived: true},
			"unassigned": {ID: "unassigned"},
		}
		team.Reviewers = map[string]access.ReviewMember{
			"stays@example.test":  {Group: "retired", Role: "reviewer"},
			"one@example.test":    {Group: group, Role: "reviewer"},
			"two@example.test":    {Group: group, Role: "review_manager"},
			"former@example.test": {Group: "former-reviewers", Disabled: true},
		}
		org.Teams[f.team] = team
		org.Teams["other-team"] = access.Team{
			ID: "other-team",
			Reviewers: map[string]access.ReviewMember{
				"other@example.test": {Group: "other-reviewers", Role: "reviewer"},
			},
		}
		s.Orgs[f.org] = org
		return nil
	}))
	require.NoError(
		t,
		f.directory.UpdateModule(t.Context(), "secrets", func(s *access.State) error {
			if s.StorageConnections == nil {
				s.StorageConnections = map[string]access.StoredStorageConnection{}
			}
			for _, item := range []struct {
				team, name         string
				writable, disabled bool
			}{
				{
					f.team,
					"Invoice evidence",
					true,
					false,
				}, {f.team, "Archive", false, false}, {f.team, "Retired", true, true}, {
					"other-team",
					"Unrelated",
					true,
					false,
				},
			} {
				id := "storage-" + uuid.NewString()
				s.StorageConnections[item.team+"/"+id] = access.StoredStorageConnection{
					TeamID:   item.team,
					Disabled: item.disabled,
					Default:  item.name == "Invoice evidence",
					Connection: filenode.Connection{
						ID:        id,
						Name:      item.name,
						Provider:  "s3",
						Container: "private-bucket",
						Secret:    "private-credential",
						Writable:  item.writable,
					},
				}
			}
			id := access.PlatformStoragePrefix + uuid.NewString()
			s.StorageConnections["/"+id] = access.StoredStorageConnection{
				Default:         true,
				PlatformManaged: true,
				Connection: filenode.Connection{
					ID:        id,
					Name:      "Shared archive",
					Provider:  "s3",
					Container: "global-bucket",
					AuthMode:  filenode.WorkloadIdentity,
				},
			}
			return nil
		}),
	)
	targetID := "wh_" + uuid.NewString()
	require.NoError(
		t,
		webhooks.Save(
			t.Context(),
			tenant.backend,
			map[string]webhooks.Target{
				targetID: {
					Destination: webhooks.Destination{
						ID:     targetID,
						Name:   "Invoices",
						URL:    "https://example.org/internal",
						Status: "active",
					},
					Key: "sealed-key",
				},
			},
			0,
		),
	)
	f.g.EnableMCP(func(_ context.Context, token string) (mcp.Identity, error) {
		identity := mcp.Identity{
			Actor:   "admin",
			Team:    f.team,
			Org:     f.org,
			Project: project.ID,
			Role:    "editor",
			ID:      "author",
			Name:    "Invoice author",
		}
		switch token {
		case "rlmcp_author":
			identity.Permissions = []string{
				"drafts:read",
				"drafts:write",
				"connections:read",
				"webhooks:read",
			}
		case "rlmcp_groups_only":
			identity.Permissions = []string{"drafts:read"}
		case "rlmcp_storage_only":
			identity.Permissions = []string{"connections:read"}
		default:
			return mcp.Identity{}, mcp.ErrUnauthorized
		}
		return identity, nil
	})
	server := httptest.NewServer(f.g)
	t.Cleanup(server.Close)
	return server
}

func TestMCPBuildsGroupedApprovalFromDiscovery(t *testing.T) {
	server := reviewAuthoringServer(t)
	connect := func(token string) *sdk.ClientSession {
		transport := &sdk.StreamableClientTransport{
			Endpoint:   server.URL + "/api/v1/mcp",
			HTTPClient: &http.Client{Transport: mcpBearer(token)},
		}
		session, err := sdk.NewClient(
			&sdk.Implementation{Name: "authoring-test", Version: "1"},
			nil,
		).
			Connect(t.Context(), transport, nil)
		require.NoError(t, err)
		t.Cleanup(func() { session.Close() })
		return session
	}
	session := connect("rlmcp_author")
	call := func(name string, args map[string]any, dst any) string {
		res, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: args})
		require.NoError(t, err)
		require.NotEmpty(t, res.Content)
		raw := res.Content[0].(*sdk.TextContent).Text
		require.False(t, res.IsError, raw)
		if dst != nil {
			require.NoError(t, json.Unmarshal([]byte(raw), dst))
		}
		return raw
	}
	advertised, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	names := map[string]bool{}
	for _, tool := range advertised.Tools {
		names[tool.Name] = true
	}
	require.True(t, names["list_review_groups"])
	require.True(t, names["list_storage_connections"])
	var projects []store.Project
	call("list_projects", nil, &projects)
	require.Len(t, projects, 1)
	require.Equal(t, "Invoices", projects[0].Name)
	var groups []string
	call("list_review_groups", nil, &groups)
	require.Len(t, groups, 2)
	require.Equal(t, "unassigned", groups[1])
	require.Contains(t, groups[0], "finance-")
	var storage mcpStorageList
	raw := call("list_storage_connections", nil, &storage)
	require.Len(t, storage.Items, 3)
	for _, private := range []string{
		"private-credential",
		"private-bucket",
		"global-bucket",
		"Retired",
		"Unrelated",
	} {
		require.NotContains(t, raw, private)
	}
	uploadID := ""
	for _, item := range storage.Items {
		if item.Name == "Invoice evidence" && item.Writable {
			uploadID = item.ID
		} else {
			require.False(t, item.Writable)
		}
	}
	require.NotEmpty(t, uploadID)
	require.Equal(t, uploadID, storage.DefaultID)
	var definition struct {
		Example map[string]any `json:"example"`
	}
	call("get_node_definition", map[string]any{"type": "approval"}, &definition)
	node := definition.Example
	node["review_group"] = groups[0]
	node["review_upload"].(map[string]any)["connection_id"] = uploadID
	body := map[string]any{
		"schema_version": "1.0",
		"name":           "Invoice approval",
		"input_schema": map[string]any{
			"type":       "object",
			"required":   []string{"amount"},
			"properties": map[string]any{"amount": map[string]any{"type": "number"}},
		},
		"steps": []any{node},
	}
	var targets []authoring.WebhookName
	namesRaw := call("list_webhook_destinations", nil, &targets)
	require.Len(t, targets, 1)
	require.NotContains(t, namesRaw, "sealed-key")
	require.NotContains(t, namesRaw, "https://")
	var catalog struct {
		RunFailed string         `json:"run_failed"`
		Example   map[string]any `json:"example"`
	}
	call("list_webhook_events", nil, &catalog)
	require.Contains(t, catalog.RunFailed, "event.data.failure")
	catalog.Example["destination_id"] = targets[0].ID
	body["webhooks"] = []any{catalog.Example}
	var created reviewedDraft
	call("create_draft", map[string]any{"project": projects[0].ID, "definition": body}, &created)
	require.NotEmpty(t, created.Definition.ID)
	var saved reviewedDraft
	call("get_draft", map[string]any{"workflow": created.Definition.ID}, &saved)
	var validation struct{ Valid bool }
	call("validate_draft", map[string]any{"definition": saved.Definition}, &validation)
	require.True(t, validation.Valid)
	require.Len(t, saved.Definition.Webhooks, 1)
	require.Equal(t, targets[0].ID, saved.Definition.Webhooks[0].Destination)
	step := saved.Definition.Steps[0]
	require.Equal(t, groups[0], step.ReviewGroup)
	require.Equal(t, uploadID, step.ReviewUpload.ConnectionID)
	require.Equal(t, []string{"Invoice", "Evidence"}, step.ReviewForm.Sections)
	require.Equal(t, "attach", step.ReviewForm.UploadWhen.Field)
	for _, tc := range []struct{ token, allowed, denied string }{
		{"rlmcp_groups_only", "list_review_groups", "list_storage_connections"},
		{"rlmcp_storage_only", "list_storage_connections", "list_review_groups"},
		{"rlmcp_storage_only", "list_storage_connections", "list_webhook_destinations"},
	} {
		restricted := connect(tc.token)
		allowed, err := restricted.CallTool(t.Context(), &sdk.CallToolParams{Name: tc.allowed})
		require.NoError(t, err)
		require.False(t, allowed.IsError)
		denied, err := restricted.CallTool(t.Context(), &sdk.CallToolParams{Name: tc.denied})
		require.NoError(t, err)
		require.True(t, denied.IsError)
		override, err := session.CallTool(
			t.Context(),
			&sdk.CallToolParams{Name: tc.allowed, Arguments: map[string]any{"team": "other-team"}},
		)
		require.NoError(t, err)
		require.True(t, override.IsError)
	}
}

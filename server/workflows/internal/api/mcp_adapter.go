package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/mcp"
	"github.com/itsneel/runloom/workflows/internal/store"
)

// MCP translates a verified connection into a narrow set of domain operations.
// No caller-provided URL, tenant header, role or lease token is forwarded.
func (g *Gateway) EnableMCP(verify mcp.Verify) {
	spec, err := documentation.ReadFile("studio.openapi.json")
	if err != nil {
		panic(err)
	}
	g.mcpNodes, err = mcp.LoadNodes(spec)
	if err != nil {
		panic(err)
	}
	g.MCP = mcp.New(verify, g.callMCP)
}

type mcpIdentityKey struct{}

func mcpTestOwner(r *http.Request) string {
	id, _ := r.Context().Value(mcpIdentityKey{}).(mcp.Identity)
	return id.Actor
}

type mcpCall struct {
	requestID string
	g         *Gateway
	s         *Server
	id        mcp.Identity
	tool      mcp.Tool
	a         mcp.Arguments
	ctx       context.Context
}

func (g *Gateway) callMCP(
	ctx context.Context,
	id mcp.Identity,
	t mcp.Tool,
	a mcp.Arguments,
) (any, error) {
	tenant, err := g.tenant(ctx, id.Team)
	if err != nil {
		return nil, errors.New("team storage unavailable")
	}
	c := mcpCall{
		requestID: uuid.NewString(),
		g:         g,
		s:         tenant.server,
		id:        id,
		tool:      t,
		a:         a,
		ctx:       ctx,
	}
	allowed := id.Allows(t)
	if id.Role != "admin" &&
		(id.Role != "editor" || strings.HasSuffix(t.Permission, ":delete") ||
			strings.HasSuffix(t.Permission, ":update")) {
		allowed = false
	}
	if !allowed {
		if err := c.audit("denied", nil); err != nil {
			return nil, err
		}
		return nil, access.ErrForbidden
	}
	write := !strings.HasPrefix(t.Name, "list_") && !strings.HasPrefix(t.Name, "get_") &&
		t.Name != "validate_draft" &&
		t.Name != "preview_transfer" &&
		t.Name != "export_release"
	if write {
		if err := c.audit("requested", nil); err != nil {
			return nil, err
		}
	}
	v, err := c.execute()
	outcome := "succeeded"
	if err != nil {
		outcome = "failed"
		if errors.Is(err, access.ErrForbidden) {
			outcome = "denied"
		}
	}
	if e := c.audit(outcome, v); e != nil {
		return nil, errors.New("audit unavailable; reconcile the operation before retrying")
	}
	return v, err
}

func (c mcpCall) audit(outcome string, result any) error {
	target := c.a.Workflow
	if target == "" {
		target = c.a.Run
	}
	if target == "" {
		target = c.a.Name
	}
	if target == "" && c.a.Transfer != nil {
		var b struct{ ID string }
		if json.Unmarshal(c.a.Transfer, &b) == nil {
			target = b.ID
		}
	}
	payload := map[string]string{
		"request_id":      c.requestID,
		"connection":      c.id.ID,
		"connection_name": c.id.Name,
		"team":            c.id.Team,
		"action":          c.tool.Name,
		"permission":      c.tool.Permission,
		"outcome":         outcome,
	}
	if len(c.a.Revision) == 64 {
		payload["reviewed_revision"] = c.a.Revision
	}
	if d, ok := result.(reviewedDraft); ok {
		target = d.Definition.ID
		payload["revision"] = d.Revision
		payload["commit_id"] = d.Commit
	}
	if raw, ok := result.(json.RawMessage); ok {
		var refs struct {
			ID         string
			WorkflowID string `json:"workflow_id"`
		}
		if json.Unmarshal(raw, &refs) == nil {
			if refs.ID != "" {
				target = refs.ID
			}
			if refs.WorkflowID != "" {
				payload["run"] = refs.WorkflowID
			}
		}
	}
	if len(target) > 200 {
		target = ""
	}
	payload["target"] = target
	_, err := c.s.modules.Audits.AppendAudit(
		store.AuditEvent{EventType: "mcp." + outcome, Actor: c.id.Actor, Payload: payload},
	)
	return err
}

func (g *Gateway) mcpActivity(w http.ResponseWriter, r *http.Request) {
	team, user := r.Header.Get("X-Runloom-Team"), principal(r).ID
	role, _ := r.Context().Value(teamRoleKey{}).(string)
	tenant, err := g.tenant(r.Context(), team)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	events, err := tenant.server.modules.Audits.ListAudit("", "", 1000)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	items := []store.AuditEvent{}
	for _, e := range events {
		if strings.HasPrefix(e.EventType, "mcp.") && (role == "admin" || e.Actor == user) {
			items = append(items, e)
		}
	}
	writeJSON(w, 200, items)
}

func (c mcpCall) execute() (any, error) {
	if strings.HasPrefix(c.tool.Permission, "webhooks:") {
		return c.webhook()
	}
	switch c.tool.Name {
	case "get_workflow_contract", "list_node_types", "get_node_definition":
		return c.g.mcpNodes.Tool(c.tool.Name, c.a.Type)
	case "list_review_groups":
		return c.reviewGroups()
	case "list_storage_connections":
		return c.storageConnections()
	case "preview_transfer", "apply_transfer":
		return c.transfer()
	case "list_published", "list_runs", "start_run", "get_run", "cancel_run":
		return c.execution()
	}
	if strings.HasPrefix(c.tool.Permission, "variables:") ||
		strings.HasPrefix(c.tool.Permission, "secrets:") ||
		strings.HasPrefix(c.tool.Permission, "connections:") {
		return c.configuration()
	}
	return c.workflow()
}

func (c mcpCall) request(method, path string, body any) (*http.Request, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(c.ctx, method, path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Runloom-Team", c.id.Team)
	r.Header.Set("X-Runloom-Actor", c.id.Actor)
	ctx := context.WithValue(
		context.WithValue(r.Context(), mcpIdentityKey{}, c.id),
		principalKey{},
		access.User{ID: c.id.Actor, Name: c.id.Actor},
	)
	return r.WithContext(context.WithValue(ctx, teamRoleKey{}, c.id.Role)), nil
}

func mcpResponse(r *http.Request, h http.Handler) (json.RawMessage, error) {
	w := &auditResponse{header: make(http.Header)}
	h.ServeHTTP(w, r)
	if w.overflow {
		return nil, errors.New("response too large")
	}
	if w.status >= 400 {
		var failure struct {
			Detail string
			Error  struct{ Message string }
		}
		_ = json.Unmarshal(w.body.Bytes(), &failure)
		if w.status == 403 {
			return nil, access.ErrForbidden
		}
		if failure.Detail == "" {
			failure.Detail = failure.Error.Message
		}
		if failure.Detail == "" {
			failure.Detail = http.StatusText(w.status)
		}
		return nil, fmt.Errorf("%d: %s", w.status, failure.Detail)
	}
	if w.body.Len() == 0 {
		return json.RawMessage("null"), nil
	}
	return w.body.Bytes(), nil
}

func (c mcpCall) studio(method, path string, body any) (json.RawMessage, error) {
	r, err := c.request(method, "/api/v1/studio/"+path, body)
	if err != nil {
		return nil, err
	}
	return mcpResponse(r, c.s.Handler())
}

func (c mcpCall) project(name string) (string, error) {
	cat, err := c.s.modules.Projects.ProjectCatalog(c.ctx)
	if err != nil {
		return "", err
	}
	if name == "" {
		name = c.id.Project
	}
	if name == "" {
		name = "default"
	}
	var matches []string
	for id, p := range cat.Projects {
		if c.id.Project != "" && id != c.id.Project {
			continue
		}
		if id == name {
			return id, nil
		}
		if strings.EqualFold(name, p.Name) {
			matches = append(matches, id)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	return "", errors.New("project unavailable or ambiguous; use list_projects")
}

func (c mcpCall) findWorkflow(value string) (string, error) {
	if value == "" {
		return "", errors.New("workflow required")
	}
	cat, err := c.s.modules.Projects.ProjectCatalog(c.ctx)
	if err != nil {
		return "", err
	}
	items, err := c.s.modules.Catalog.List()
	if err != nil {
		return "", err
	}
	matches := []string{}
	for _, item := range items {
		if c.id.Project != "" && cat.WorkflowProject(item.ID) != c.id.Project {
			continue
		}
		if item.ID == value {
			return item.ID, nil
		}
		if strings.EqualFold(item.Name, value) {
			matches = append(matches, item.ID)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return "", fmt.Errorf(
			"ambiguous workflow name; choose one of %s",
			strings.Join(matches, ", "),
		)
	}
	return "", errors.New("workflow unavailable")
}

func (c mcpCall) scoped(id string) error {
	if c.id.Project == "" {
		return nil
	}
	cat, err := c.s.modules.Projects.ProjectCatalog(c.ctx)
	if err != nil {
		return err
	}
	if cat.WorkflowProject(id) != c.id.Project {
		return access.ErrForbidden
	}
	return nil
}
func wfPath(id string) string { return "definitions/" + url.PathEscape(id) }

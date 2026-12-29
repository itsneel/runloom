package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/consumer"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func (c mcpCall) execution() (any, error) {
	a := c.a
	machine := c.id.Client != ""
	account := consumer.Account{}
	if machine {
		// Older MCP-only connections could not execute with consumer scopes.
		// Require a fresh administrator grant before enabling those tools.
		if !c.id.Dedicated {
			return nil, access.ErrForbidden
		}
		state, _, err := c.g.Directory.Repo.Module("consumers").ReadOwned(c.ctx)
		if err != nil {
			return nil, err
		}
		account = state.ServiceAccounts[c.id.Client]
		if account.Status != "active" || account.Generation != c.id.Generation ||
			account.TeamID != c.id.Team || account.OrgID != c.id.Org ||
			!account.MCPOnly() {
			return nil, access.ErrForbidden
		}
	} else {
		account.ClientID = "mcp-user-" + digest([]string{c.id.Team, c.id.Actor})[:32]
		account.TeamID = c.id.Team
		account.RequestsPerMinute = 60
		account.MaxConcurrentRuns = 100
	}
	// Apply the connection's permissions to this request-local copy only. The
	// registered account retains its workflow grants, quotas and run ownership.
	account.Scopes = c.id.Permissions
	path := "runs"
	method := "GET"
	var body any
	switch c.tool.Name {
	case "list_published", "list_runs", "start_run":
		if !machine && c.tool.Name != "list_runs" {
			items, err := c.s.modules.Catalog.List()
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				if item.PublishedKind != "child" && len(item.PublishedVersions) > 0 {
					if err := c.scoped(item.ID); err == nil {
						account.Grants = append(
							account.Grants,
							consumer.Grant{DefinitionID: item.ID, Versions: item.PublishedVersions},
						)
					} else if !errors.Is(err, access.ErrForbidden) {
						return nil, err
					}
				}
			}
		}
		if c.tool.Name != "start_run" {
			query := url.Values{}
			if a.After != "" {
				query.Set("after", a.After)
			}
			if a.Limit != 0 {
				query.Set("limit", strconv.Itoa(a.Limit))
			}
			if c.tool.Name == "list_published" {
				path = "workflows"
			}
			path += "?" + query.Encode()
		} else {
			// Resolve names only among callable published grants; unpublished drafts remain
			// private.
			ids := []string{}
			grants, err := publishedGrants(c.s, account)
			if err != nil {
				return nil, err
			}
			for _, g := range grants {
				if !slices.Contains(g.Versions, a.Version) {
					continue
				}
				d, err := c.s.modules.Catalog.Get(g.DefinitionID, &a.Version)
				if err != nil {
					return nil, err
				}
				if d.Kind == "child" {
					continue
				}
				if g.DefinitionID == a.Workflow {
					ids = []string{g.DefinitionID}
					break
				}
				if d.Name == a.Workflow {
					ids = append(ids, d.ID)
				}
			}
			if len(ids) != 1 {
				return nil, errors.New(
					"select an unambiguous workflow and exact version from list_published",
				)
			}
			method = "POST"
			body = map[string]any{"definition_id": ids[0], "version": a.Version, "input": a.Input}
		}
	case "get_run", "cancel_run":
		if a.Run == "" || len(a.Run) > 200 || strings.ContainsAny(a.Run, "/?#%") {
			return nil, errors.New("run ID required")
		}
		rec, err := c.s.modules.Runs.GetRun(a.Run)
		if err != nil && (!machine || !errors.Is(err, store.ErrNotFound)) {
			return nil, err
		}
		if !machine || rec.MCPTestOwner == c.id.Actor {
			// Personal reads already require an active editor/admin connection
			// with runs:read. Match Studio within the verified team and project.
			if err = c.scoped(rec.DefinitionID); err != nil {
				return nil, err
			}
			if machine && rec.TriggerType != "draft_test" && rec.TriggerType != "child_test" {
				return nil, access.ErrForbidden
			}
			path = "runs/" + a.Run
			if c.tool.Name == "cancel_run" {
				path += "/cancel"
				method = "POST"
			}
			return c.studio(method, path, nil)
		}
		path = "runs/" + a.Run
		if c.tool.Name == "cancel_run" {
			method = "POST"
			path += "/cancel"
		}
	}
	r, err := c.request(method, "/api/v1/"+path, body)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Idempotency-Key", a.Key)
	if c.g.ConsumerStore == nil {
		return nil, fmt.Errorf("execution admission unavailable")
	}
	return mcpResponse(
		r,
		http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				c.g.serveAccountExecution(w, r, account, c.id.Permissions)
			},
		),
	)
}

// personalMCPRuns keeps the MCP summary format without returning the stored
// inputs, state or output. get_run handles payload access for a specific run.
func (s *Server) personalMCPRuns(
	w http.ResponseWriter,
	r *http.Request,
	project string,
	limit, offset int,
) error {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	filter := store.RunFilter{Limit: limit + 1, Offset: offset}
	if err := filter.Validate(); err != nil {
		return cerror(422, "invalid_pagination", err.Error())
	}
	if project != "" {
		cat, err := s.modules.Projects.ProjectCatalog(ctx)
		if err != nil {
			return err
		}
		filter.ScopeToProject(cat, project)
	}
	rows, err := s.modules.Runs.SearchRuns(ctx, filter)
	if err != nil {
		return err
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		if offset+limit <= store.MaxRunOffset {
			next = strconv.Itoa(offset + limit)
		}
	}
	items := make([]map[string]any, 0, len(rows))
	for _, run := range rows {
		item := map[string]any{
			"id":            run.WorkflowID,
			"definition_id": run.DefinitionID,
			"version":       run.DefinitionVersion,
			"status":        run.TemporalStatus,
			"created_at":    run.CreatedAt,
		}
		if run.TemporalRunID != "" {
			item["run_id"] = run.TemporalRunID
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
	return nil
}

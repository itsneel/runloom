package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/example/runloom/workflows/internal/access"
	"github.com/example/runloom/workflows/internal/consumer"
	"github.com/example/runloom/workflows/internal/store"
)

func (c mcpCall) execution() (any, error) {
	a := c.a
	machine := c.id.Client != ""
	account := consumer.Account{}
	if machine {
		state, _, err := c.g.Directory.Repo.Module("consumers").ReadOwned(c.ctx)
		if err != nil {
			return nil, err
		}
		account = state.ServiceAccounts[c.id.Client]
		if account.Status != "active" || account.Generation != c.id.Generation || account.TeamID != c.id.Team || !slices.Contains(account.Scopes, "mcp:access") {
			return nil, access.ErrForbidden
		}
	} else {
		account.ClientID = "mcp-user-" + digest([]string{c.id.Team, c.id.Actor})[:32]
		account.TeamID = c.id.Team
		account.Scopes = c.id.Permissions
		account.RequestsPerMinute = 60
		account.MaxConcurrentRuns = 100
	}
	path := "runs"
	method := "GET"
	var body any
	switch c.tool.Name {
	case "list_published", "list_runs", "start_run":
		if !machine {
			items, err := c.s.modules.Catalog.List()
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				if item.PublishedKind != "child" && len(item.PublishedVersions) > 0 {
					if err := c.scoped(item.ID); err == nil {
						account.Grants = append(account.Grants, consumer.Grant{DefinitionID: item.ID, Versions: item.PublishedVersions})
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
			// Resolve names only among callable published grants; unpublished drafts remain private.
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
				return nil, errors.New("select an unambiguous workflow and exact version from list_published")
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
			if err = c.scoped(rec.DefinitionID); err != nil {
				return nil, err
			}
			if !machine && !sensitiveRunAccess(c.id.Role) && c.tool.Name == "get_run" {
				return nil, access.ErrForbidden
			}
			if machine && (!slices.Contains(c.id.Scopes, c.tool.Permission) || !slices.Contains(account.Scopes, c.tool.Permission)) {
				return nil, access.ErrForbidden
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
	scopes := c.id.Scopes
	if !machine {
		scopes = c.id.Permissions
	}
	return mcpResponse(r, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { c.g.serveAccountExecution(w, r, account, scopes) }))
}

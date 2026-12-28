package services

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/management/internal/access"
	"github.com/itsneel/runloom/management/internal/api"
	"github.com/itsneel/runloom/management/internal/config"
	"github.com/itsneel/runloom/management/internal/store"
	"github.com/itsneel/runloom/management/internal/usage"
	"github.com/itsneel/runloom/sdk/go-auth/servicetoken"
)

type Internal struct {
	Trust     servicetoken.Verifier
	Root      store.Backend
	Gateway   *api.Gateway
	TeamPool  *store.TeamPool
	Directory *access.Directory
	Verifier  access.Verifier
	OpenTeam  func(*http.Request, string) (store.Backend, func(), error)
}

func (h *Internal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	caller := caller(h.Trust, r)
	if caller == "" {
		http.Error(w, "service authentication required", 401)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method not allowed", 405)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/internal/v1/")
	if path == "organization-purge" {
		h.purgeOrganization(w, r, caller)
		return
	}
	parts := strings.Split(path, "/")
	if len(parts) != 4 || parts[0] != "teams" {
		http.NotFound(w, r)
		return
	}
	team, err := uuid.Parse(parts[1])
	if err != nil || team.String() != parts[1] {
		http.Error(w, "invalid team", 400)
		return
	}
	op := parts[2] + "/" + parts[3]
	// Operation permissions are independent of routing and database credentials.
	allowed := false

	{
		allowed = (caller == "workflows" || caller == "worker") &&
			(strings.HasPrefix(op, "prompts/") || op == "policies/get" ||
				strings.HasPrefix(op, "usage/"))
		if op == "usage/begin" || op == "usage/finish" {
			allowed = caller == "worker"
		}
	}
	if !allowed {
		reply(w, nil, access.ErrForbidden)
		return
	}
	// A late worker request must not create storage again after a purge.
	if config.Value("RUNLOOM_ORGANIZATION_DELETION_ENABLED") == "true" {
		state, _, err := h.Directory.Repo.Module("identity").ReadOwned(r.Context())
		if err != nil {
			reply(w, nil, ErrUnavailable)
			return
		}
		if !hasActiveTeam(state, parts[1]) {
			reply(w, nil, access.ErrForbidden)
			return
		}
	}
	b, release, err := h.OpenTeam(r, parts[1])
	if err != nil {
		reply(w, nil, err)
		return
	}
	defer release()
	ctx := r.Context()
	switch op {
	case "policies/get":
		var p struct{}
		if !decode(w, r, &p) {
			return
		}
		v, e := b.ProjectCatalog(ctx)
		if op == "projects/get" {
			v.BudgetPolicies = nil
			v.BudgetChanges = nil
			v.EditLocks = nil
		} else {
			v.Projects = nil
			v.WorkflowProjects = nil
			v.EditLocks = nil
		}
		reply(w, v, e)
	case "prompts/get":
		var p struct {
			ID      string
			Version int
		}
		if !decode(w, r, &p) {
			return
		}
		v, e := b.GetPrompt(ctx, p.ID, p.Version)
		reply(w, v, e)
	case "prompts/list":
		var p struct{}
		if !decode(w, r, &p) {
			return
		}
		v, e := b.ListPrompts(ctx)
		reply(w, v, e)
	case "prompts/history":
		var p struct{ ID string }
		if !decode(w, r, &p) {
			return
		}
		v, e := b.PromptHistory(ctx, p.ID)
		reply(w, v, e)
	case "usage/begin":
		var p usage.Entry
		if !decode(w, r, &p) {
			return
		}
		v, e := b.BeginUsage(ctx, p)
		reply(w, v, e)
	case "usage/finish":
		var p usage.Entry
		if !decode(w, r, &p) {
			return
		}
		e := b.FinishUsage(ctx, p)
		reply(w, e == nil, e)
	case "usage/query":
		var p usage.Filter
		if !decode(w, r, &p) {
			return
		}
		v, e := b.QueryUsage(ctx, p)
		reply(w, v, e)
	case "usage/aggregate":
		var p struct{ Start, End string }
		if !decode(w, r, &p) {
			return
		}
		v, e := b.AggregateSpend(ctx, p.Start, p.End)
		reply(w, v, e)
	default:
		http.NotFound(w, r)
	}
}

func hasActiveTeam(state access.State, id string) bool {
	for _, org := range state.Orgs {
		if _, ok := org.Teams[id]; ok {
			return true
		}
	}
	return false
}

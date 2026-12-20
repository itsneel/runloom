package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

// Explicit projections keep run payloads, variable values, credential details,
// prompt templates and node configuration out of the Spotlight response.
type spotlightItem struct {
	Type     string   `json:"type"`
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Detail   string   `json:"detail,omitempty"`
	Workflow string   `json:"workflow,omitempty"`
	Project  string   `json:"project,omitempty"`
	Status   string   `json:"status,omitempty"`
	Date     string   `json:"date,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Storage  bool     `json:"storage,omitempty"`
}

type spotlightResult struct {
	Items       []spotlightItem `json:"items"`
	Unavailable []string        `json:"unavailable,omitempty"`
	Next        string          `json:"next,omitempty"`
}

func (s *Server) studioSpotlight(w http.ResponseWriter, r *http.Request) {
	role, ok := r.Context().Value(teamRoleKey{}).(string)
	team := r.Header.Get("X-Runloom-Team")
	if !ok || team == "" || role == "" {
		writeError(w, 403, errors.New("select a team you belong to"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	switch r.URL.Query().Get("scope") {
	case "schedules":
		if !sensitiveRunAccess(role) {
			writeJSON(w, 200, spotlightResult{Items: []spotlightItem{}})
			return
		}
		s.scheduleList(w, r, true)
		return
	case "recent":
		ids := r.URL.Query()["workflow_id"]
		if len(ids) == 0 || len(ids) > 8 {
			writeError(w, 400, errors.New("provide one to eight recent workflow IDs"))
			return
		}
		result := spotlightResult{Items: []spotlightItem{}}
		for _, id := range ids {
			if id == "" || len(id) > 256 || ctx.Err() != nil {
				continue
			}
			if run, err := s.modules.Runs.GetRun(id); err == nil {
				result.Items = append(result.Items, spotlightRunItem(run))
			}
		}
		writeJSON(w, 200, result)
		return
	case "runs":
		s.spotlightRuns(w, r)
		return
	case "", "catalog":
	default:
		writeError(w, 400, errors.New("invalid Spotlight scope"))
		return
	}
	result := spotlightResult{Items: []spotlightItem{}}
	catalog, err := s.modules.Projects.ProjectCatalog(ctx)
	if err != nil {
		writeProjectError(w, err)
		return
	}
	for _, p := range catalog.Projects {
		result.Items = append(
			result.Items,
			spotlightItem{
				Type:    "project",
				ID:      p.ID,
				Name:    p.Name,
				Project: p.ID,
				Date:    p.UpdatedAt,
			},
		)
	}
	if err = s.spotlightDefinitions(ctx, catalog, &result); err != nil {
		result.Unavailable = append(result.Unavailable, "workflows")
	}
	entries, err := s.modules.Prompts.ListPrompts(ctx)
	if err != nil {
		result.Unavailable = append(result.Unavailable, "prompts")
	} else {
		for _, p := range entries {
			status := "draft"
			if p.Published {
				status = "published"
			}
			result.Items = append(
				result.Items,
				spotlightItem{
					Type:   "prompt",
					ID:     p.ID,
					Name:   p.Name,
					Detail: p.Description,
					Date:   p.UpdatedAt,
					Status: status,
				},
			)
		}
	}
	canEdit := role == "admin" || role == "editor"
	if canEdit {
		s.spotlightConfiguration(ctx, team, role, &result)
	}
	if webhooks.Settings().Enabled {
		targets, _, err := webhooks.Targets(ctx, s.modules)
		if err != nil {
			result.Unavailable = append(result.Unavailable, "webhooks")
		} else {
			for _, target := range targets {
				d := target.Destination
				item := spotlightItem{Type: "webhook", ID: d.ID, Name: d.Name, Status: d.Status}
				// Destination paths and query strings may contain bearer credentials.
				if u, err := url.Parse(d.URL); canEdit && err == nil {
					item.Detail = u.Host
				}
				result.Items = append(result.Items, item)
			}
		}
	}
	sort.SliceStable(result.Items, func(i, j int) bool {
		a, b := result.Items[i], result.Items[j]
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		if a.Workflow != b.Workflow {
			return a.Workflow < b.Workflow
		}
		return a.ID < b.ID
	})
	writeJSON(w, 200, result)
}

func (s *Server) spotlightDefinitions(
	ctx context.Context,
	projects store.ProjectCatalog,
	result *spotlightResult,
) error {
	retired, err := s.modules.Catalog.Retirements(ctx)
	if err != nil {
		return err
	}
	return s.modules.Catalog.VisitCurrentDefinitions(ctx, func(d model.Definition) error {
		status := "published"
		if d.Version == 0 {
			status = "draft"
		}
		if _, ok := retired[d.ID]; ok {
			status = "retired"
		}
		project := projects.WorkflowProject(d.ID)
		items := []spotlightItem{
			{
				Type:    "workflow",
				ID:      d.ID,
				Name:    d.Name,
				Detail:  d.Description,
				Status:  status,
				Project: project,
			},
		}
		add := func(id, name, kind string) {
			if id == "" {
				return
			}
			items = append(
				items,
				spotlightItem{
					Type:     "node",
					ID:       id,
					Name:     name,
					Detail:   kind,
					Workflow: d.ID,
					Project:  project,
				},
			)
		}
		add("@trigger", "Trigger", d.Trigger.Type)
		var walk func([]model.Step)
		walk = func(steps []model.Step) {
			for _, step := range steps {
				add(step.ID, step.Name, step.Type)
				walk(step.Then)
				walk(step.Else)
				for _, b := range step.Branches {
					walk(b.Steps)
				}
			}
		}
		walk(d.Steps)
		for _, h := range d.SignalHandlers {
			add("@handler:"+h.ID, h.Name, "signal "+h.SignalName)
			walk(h.Steps)
		}
		result.Items = append(result.Items, items...)
		return ctx.Err()
	})
}

func (s *Server) spotlightConfiguration(
	ctx context.Context,
	team, role string,
	result *spotlightResult,
) {
	env, err := s.modules.Projects.Environment(ctx)
	if err != nil {
		result.Unavailable = append(result.Unavailable, "variables")
	} else {
		for name := range env {
			result.Items = append(
				result.Items,
				spotlightItem{Type: "variable", ID: name, Name: name},
			)
		}
	}
	state, _, err := s.spotlightDirectory.Module("secrets").ReadOwned(ctx)
	if err != nil {
		result.Unavailable = append(result.Unavailable, "secrets and connections")
	} else {
		for _, v := range state.Secrets {
			if v.TeamID == team {
				result.Items = append(
					result.Items,
					spotlightItem{Type: "secret", ID: v.Name, Name: v.Name},
				)
			}
		}
		for _, v := range state.Connections {
			if v.TeamID == team {
				c := v.Connection
				result.Items = append(
					result.Items,
					spotlightItem{Type: "connection", ID: c.ID, Name: c.Name, Detail: c.Provider},
				)
			}
		}
		storage, _, _ := teamStorageList(state, team)
		for _, c := range storage {
			result.Items = append(
				result.Items,
				spotlightItem{
					Type:    "connection",
					ID:      c.ID,
					Name:    c.Name,
					Detail:  c.Provider,
					Storage: true,
				},
			)
		}
	}
	if role != "admin" {
		return
	}
	accounts, _, err := s.spotlightDirectory.Module("consumers").ReadOwned(ctx)
	if err != nil {
		result.Unavailable = append(result.Unavailable, "service accounts")
		return
	}
	for _, a := range accounts.ServiceAccounts {
		if a.TeamID == team {
			result.Items = append(
				result.Items,
				spotlightItem{
					Type:   "service-account",
					ID:     a.ClientID,
					Name:   a.Name,
					Status: a.Status,
				},
			)
		}
	}
}

func spotlightRunItem(v store.RunRecord) spotlightItem {
	return spotlightItem{
		Type:     "run",
		ID:       v.WorkflowID,
		Name:     v.WorkflowID,
		Workflow: v.DefinitionID,
		Detail:   v.TemporalRunID,
		Status:   store.RunStatus(v),
		Tags:     v.Tags,
		Date:     v.CreatedAt,
	}
}

func (s *Server) spotlightRuns(w http.ResponseWriter, r *http.Request) {
	f, err := runFilter(r)
	f.Limit = 40
	if err == nil {
		err = f.Validate()
	}
	if err != nil {
		writeError(w, 400, err)
		return
	}
	projects, err := s.modules.Projects.ProjectCatalog(r.Context())
	if err != nil {
		writeProjectError(w, err)
		return
	}
	if project := strings.TrimSpace(r.URL.Query().Get("project_id")); project != "" {
		if _, ok := projects.Projects[project]; !ok {
			writeProjectError(w, store.ErrProjectNotFound)
			return
		}
		f.ScopeToProject(projects, project)
	}
	page, err := s.modules.Runs.SearchRunPage(r.Context(), f)
	if err != nil {
		writeError(w, 503, errors.New("run results unavailable in Spotlight"))
		return
	}
	result := spotlightResult{Items: []spotlightItem{}}
	for _, v := range page.Runs {
		item := spotlightRunItem(v)
		item.Project = projects.WorkflowProject(v.DefinitionID)
		result.Items = append(result.Items, item)
	}
	if page.Next != nil {
		result.Next = page.Next.Encode()
	}
	writeJSON(w, 200, result)
}

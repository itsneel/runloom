package api

import (
	"errors"
	"net/http"
	"sort"

	"github.com/itsneel/runloom/workflows/internal/access"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func activeReviewGroupIDs(team access.Team) []string {
	groups := []string{}
	seen := map[string]bool{}
	for id, group := range team.ReviewGroups {
		seen[id] = true
		if !group.Archived {
			groups = append(groups, id)
		}
	}
	for _, member := range team.Reviewers {
		for _, group := range member.Groups() {
			if !seen[group] {
				seen[group] = true
				groups = append(groups, group)
			}
		}
	}
	sort.Strings(groups)
	return groups
}

type reviewUsage map[string]map[string]bool

func (usage reviewUsage) record(d model.Definition) error {
	add := func(group string) {
		if group == "" {
			return
		}
		if usage[group] == nil {
			usage[group] = map[string]bool{}
		}
		usage[group][d.ID] = true
	}
	var visit func([]model.Step)
	visit = func(steps []model.Step) {
		for _, step := range steps {
			add(step.ReviewGroup)
			if step.ReviewDeadline != nil {
				add(step.ReviewDeadline.EscalateTo)
			}
			visit(step.Then)
			visit(step.Else)
			for _, branch := range step.Branches {
				visit(branch.Steps)
			}
		}
	}
	visit(model.ExecutionSteps(d))
	return nil
}

func (s *Server) reviewGroupUsage(w http.ResponseWriter, r *http.Request) {
	s.writeReviewGroupUsage(w, r, nil)
}

// Studio includes archived groups. Review receives counts only for active roster IDs.
func (s *Server) writeReviewGroupUsage(w http.ResponseWriter, r *http.Request, groups []string) {
	usage := reviewUsage{}
	if err := s.modules.Catalog.VisitDefinitions(r.Context(), usage.record); err != nil {
		writeError(w, 500, errors.New("review group usage unavailable"))
		return
	}
	counts := map[string]int{}
	if groups == nil {
		for id, definitions := range usage {
			counts[id] = len(definitions)
		}
	} else {
		for _, id := range groups {
			counts[id] = len(usage[id])
		}
	}
	writeJSON(w, 200, counts)
}

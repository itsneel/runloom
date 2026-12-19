package api

import (
	"errors"
	"net/http"

	"github.com/itsneel/runloom/workflows/internal/model"
)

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
	usage := reviewUsage{}
	if err := s.modules.Catalog.VisitDefinitions(r.Context(), usage.record); err != nil {
		writeError(w, 500, errors.New("review group usage unavailable"))
		return
	}
	counts := map[string]int{}
	for id, definitions := range usage {
		counts[id] = len(definitions)
	}
	writeJSON(w, 200, counts)
}

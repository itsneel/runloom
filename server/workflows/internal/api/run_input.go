package api

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

func (s *Server) prepareRun(
	r *http.Request,
	value model.Definition,
	input map[string]any,
) (model.RunInput, error) {
	if value.Kind == "child" {
		return model.RunInput{}, fmt.Errorf(
			"child workflows can only be started by a parent workflow",
		)
	}
	return s.prepareRunSnapshots(r, value, input, false)
}

func (s *Server) prepareRunSnapshots(
	r *http.Request,
	value model.Definition,
	input map[string]any,
	scheduled bool,
) (model.RunInput, error) {
	if len(value.ExternalSignals()) != 0 {
		return model.RunInput{}, fmt.Errorf(
			"external-only signals require a consumer API run started by a service account " +
				"with runs:signal",
		)
	}
	if value.RequiresCallbackFiles() {
		return model.RunInput{}, fmt.Errorf(
			"this workflow requires a file callback. Start it with a service account " +
				"granted runs:callback through the consumer API",
		)
	}
	return s.runSnapshots(r, value, input, scheduled, false)
}

func (s *Server) runSnapshots(
	r *http.Request,
	value model.Definition,
	input map[string]any,
	scheduled, draft bool,
) (model.RunInput, error) {
	retired, err := s.modules.Catalog.Retirements(r.Context())
	if err != nil {
		return model.RunInput{}, err
	}
	if _, ok := retired[value.ID]; ok {
		return model.RunInput{}, store.ErrRetired
	}
	var dependencies map[string]model.Definition
	if draft {
		dependencies, err = definition.ResolveDraftDependencies(
			value,
			s.draftChildLookup(r, nil),
			nil,
		)
	} else {
		dependencies, err = definition.ResolveDependencies(value, s.modules.Catalog.Get)
	}
	if err != nil {
		return model.RunInput{}, err
	}
	// Layout belongs to the saved definition, never the executable snapshot.
	value.Layout = nil
	for key, child := range dependencies {
		child.Layout = nil
		dependencies[key] = child
		if _, ok := retired[child.ID]; ok {
			return model.RunInput{}, fmt.Errorf("%w: pinned child %s", store.ErrRetired, child.ID)
		}
	}
	result := model.RunInput{
		Definition:  value,
		Definitions: dependencies,
		Input:       input,
		TeamID:      r.Header.Get("X-Runloom-Team"),
		Actor:       requestActor(r, "api-user"),
	}
	if s.orgID != "" {
		projects, err := s.modules.Projects.ProjectCatalog(r.Context())
		if err != nil {
			return result, fmt.Errorf("project metadata unavailable")
		}
		metadata := func(d model.Definition) model.ExecutionMetadata {
			raw, _ := json.Marshal(d)
			return model.ExecutionMetadata{
				Namespace:         s.namespace,
				OrgID:             s.orgID,
				TeamID:            result.TeamID,
				ProjectID:         projects.WorkflowProject(d.ID),
				DefinitionID:      d.ID,
				DefinitionVersion: d.Version,
				Source:            "manual",
				SnapshotID:        fmt.Sprintf("%x", sha256.Sum256(raw)),
			}
		}
		m := metadata(value)
		result.Metadata = &m
		result.ChildMetadata = map[string]model.ExecutionMetadata{}
		for key, d := range dependencies {
			result.ChildMetadata[key] = metadata(d)
		}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return result, err
	}
	if len(raw) > definition.MaxDefinitionBytes {
		return result, fmt.Errorf("run input and pinned definitions exceed 1 MiB")
	}
	if req := definition.EnvironmentRequest(value, dependencies); req != nil {
		// Adding a JSON field costs seven bytes for the comma, quoted key and colon.
		req.MaxBytes = definition.MaxDefinitionBytes - len(raw) - len(`,"env":`)
		if scheduled {
			result.ScheduledEnvironment = req
			encoded, err := json.Marshal(result)
			if err != nil {
				return result, err
			}
			if len(encoded) > definition.MaxDefinitionBytes {
				return result, fmt.Errorf("scheduled workflow input exceeds 1 MiB")
			}
		} else {
			values, err := s.modules.Projects.Environment(r.Context())
			if err != nil {
				return result, fmt.Errorf("team workflow variables unavailable: %w", err)
			}
			result.Env, err = definition.SnapshotEnvironment(*req, values)
			if err != nil {
				return result, err
			}
		}
	}
	if draft {
		// A team may test before its first publication. Provision terminal event
		// reconciliation once, and check only the explicitly opted-in destinations.
		groups := [][]model.Subscription{
			webhooks.Subscriptions(model.RunInput{Definition: value, IsTest: true}),
		}
		for _, child := range dependencies {
			groups = append(
				groups,
				webhooks.Subscriptions(
					model.RunInput{Definition: child, IsTest: true, Source: "child"},
				),
			)
		}
		if err := s.checkHookTargets(r, groups...); err != nil {
			return result, err
		}
	}
	return result, nil
}

func tagRun(input *model.RunInput, id, source string, test bool) {
	input.Source, input.IsTest = source, test
	if input.Metadata != nil {
		input.Metadata.RootExecutionID = id
		input.Metadata.Source = source
		input.Metadata.IsTest = test
	}
}

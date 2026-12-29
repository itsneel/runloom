package debugger

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
	"github.com/itsneel/runloom/workflows/internal/store"
)

// Evaluator is registered exclusively on the debug queue.
type Evaluator struct {
	Admin   func(context.Context, string, string) bool
	Preview activities.DebugPreview
	Teams   *store.TeamPool
	HTTP    *activities.HTTP
}

// PrepareSnapshot removes authoring-only data and projects simulated effects
// down to the fields the inspector and control-flow interpreter actually need.
func PrepareSnapshot(in *engine.DebugInput) error {
	in.LiveTargets = nil
	if in.Mode == "hybrid" || in.Mode == "live" {
		for _, n := range in.Definition.Steps {
			if liveTarget(n) {
				in.LiveTargets = append(in.LiveTargets, n.ID)
			}
		}
	}
	strip := func(d *model.Definition) error {
		d.Webhooks = nil
		d.Layout = nil
		d.Description = ""
		d.SignalHandlers = nil
		d.InputSchema = nil
		d.Output = mask(d.Output)
		return prepareSteps(d.Steps)
	}
	if err := strip(&in.Definition); err != nil {
		return err
	}
	for id, child := range in.Children {
		if err := strip(&child); err != nil {
			return err
		}
		in.Children[id] = child
	}
	return nil
}

// Evaluate isolates simulations and routes only confirmed HTTP effects to the live sender.
func (a Evaluator) Evaluate(
	ctx context.Context,
	e engine.DebugEval,
) (engine.DebugEvaluation, error) {
	in := e.Session
	blocked := func(reason string) (engine.DebugEvaluation, error) {
		return engine.DebugEvaluation{Status: "blocked", Error: reason}, nil
	}
	backend, err := a.Teams.Acquire(ctx, in.TeamID)
	if err != nil {
		return blocked("team_unavailable")
	}
	lock, err := backend.EditLock(ctx, in.Definition.ID)
	defer func() {
		if closeErr := backend.Close(ctx); closeErr != nil {
			return
		}
	}()
	if err != nil || !lock.Locked || lock.Owner != in.Owner || lock.DebugLease != in.LockToken {
		return blocked("edit_lock_lost")
	}
	values, credentials, err := backend.EnvironmentSettings(ctx)
	if err != nil || in.EnvironmentDigest != EnvironmentDigest(values, credentials) {
		return blocked("team_variables_changed")
	}
	if e.Authorization != "" {
		return a.send(ctx, backend, e)
	}
	req := NodeRequest{Step: e.Step, Values: maps.Clone(e.Values), Mock: e.Mock}
	single := model.Definition{Steps: []model.Step{e.Step}}
	if e.Step.HTTP != nil {
		preview, err := a.Preview.Run(
			ctx,
			activities.DebugPreviewInput{TeamID: in.TeamID, Step: e.Step, Values: e.Values},
		)
		if err != nil {
			return blocked("preview_unavailable")
		}
		req.Preview = preview.Preview
		req.Preview["policy"] = preview.Status
		req.Preview["message"] = preview.Message
	} else if env := definition.EnvironmentRequest(single, nil); env != nil {
		env.MaxBytes = MaxBytes
		values, err := a.Preview.LoadEnvironment(ctx, in.TeamID, *env)
		if err != nil {
			return blocked("missing_variable")
		}
		req.Values["env"] = values
	}
	result := EvaluateNode(ctx, req)
	out := engine.DebugEvaluation{
		Preview: result.Preview,
		Result:  result.Result,
		Output:  result.Output,
		Origin:  "dry_run",
		Error:   result.Error,
	}
	if e.Mock != nil {
		out.Origin = "mocked"
	}
	if result.Error != "" {
		out.Status = "blocked"
		if e.Mock != nil || e.Step.Type == "fail" {
			out.Status = "failed"
			out.Retryable = true
		}
	}
	return out, nil
}

// EnvironmentDigest freezes the variable revision without recording values.
func EnvironmentDigest(
	values map[string]any, credentials map[string]privatehttp.Credential,
) string {
	raw, err := json.Marshal([]any{values, credentials})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func prepareSteps(steps []model.Step) error {
	for i := range steps {
		n := &steps[i]
		n.Code = nil
		n.PromptTemplate = nil
		n.SystemPrompt = ""
		n.OutputSchema = nil
		n.Prompt = ""
		n.PromptInputs = nil
		n.ReviewFields = nil
		n.ReviewEvidence = ""
		if n.Database != nil {
			n.Database = nil
		}
		if n.Integration != nil {
			n.Integration = nil
		}
		if n.File != nil {
			n.File = nil
		}
		if n.Email != nil {
			n.Email = nil
		}
		if n.HTTP != nil {
			safe, err := PreviewStep(*n)
			if err != nil {
				return err
			}
			n.HTTP = safe.HTTP
		}
		var err error
		n.With, err = Sanitize(n.With)
		if err != nil {
			return errors.New("step mapping exceeds preview limit")
		}
		if err = prepareSteps(n.Then); err != nil {
			return err
		}
		if err = prepareSteps(n.Else); err != nil {
			return err
		}
		for j := range n.Branches {
			if err = prepareSteps(n.Branches[j].Steps); err != nil {
				return err
			}
		}
	}
	return nil
}

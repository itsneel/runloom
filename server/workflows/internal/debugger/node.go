package debugger

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

// NodeRequest has no execution client or credentials. Only the caller can
// provide a read-only request preview from a worker.
type NodeRequest struct {
	Step    model.Step
	Values  map[string]any
	Mock    map[string]any
	Preview map[string]any
}

// NodeResult preserves scalar/array output for the next step as well as a
// consistent object for the Studio inspector.
type NodeResult struct {
	Preview   map[string]any `json:"preview"`
	Result    map[string]any `json:"result,omitempty"`
	Output    any            `json:"-"`
	Error     string         `json:"error,omitempty"`
	Simulated bool           `json:"simulated"`
}

// EvaluateNode allows only known deterministic built-ins. No external adapter
// is reachable through this entry point, even for a malformed mock.
func EvaluateNode(ctx context.Context, req NodeRequest) NodeResult {
	out := NodeResult{Preview: req.Preview, Simulated: true}
	if out.Preview == nil {
		out.Preview = map[string]any{}
	}
	n := req.Step
	if n.Type != "http" {
		preview, err := resolvePreview(n, req.Values)
		if err != nil {
			out.Error = "Supply the missing sample or upstream value."
			return out
		}
		out.Preview, err = Sanitize(preview)
		if err != nil {
			out.Error = "Preview exceeds the safe limit."
			return out
		}
	}
	var result any
	var err error
	switch {
	case req.Mock != nil:
		if req.Mock["error"] == "timeout" {
			out.Error = "Simulated timeout."
			return out
		}
		result = req.Mock
	case n.Type == "transform" || n.Type == "collection" || n.Type == "merge":
		if n.Data == nil {
			out.Error = "Missing data mapping."
			return out
		}
		result, err = definition.RunData(n.Data, req.Values)
	case n.Type == "condition" && n.If != nil:
		var choice bool
		choice, err = definition.Evaluate(n.If, req.Values)
		result = map[string]any{"matched": choice}
	case n.Type == "end":
		result = out.Preview
	case n.Type == "activity":
		switch n.Activity {
		case "runloom.echo":
			result, err = activities.Echo(ctx, out.Preview)
		case "runloom.compose":
			result, err = activities.Compose(ctx, out.Preview)
		case "runloom.sum":
			result, err = activities.Sum(ctx, out.Preview)
		default:
			out.Error = "Supply a mock response."
			return out
		}
	case n.Type == "fail":
		out.Error = "Explicit failure."
		return out
	default:
		out.Error = "Supply a mock response."
		return out
	}
	if err != nil {
		out.Error = "Check input types and resolved mappings."
		return out
	}
	object, ok := result.(map[string]any)
	if !ok {
		object = map[string]any{"value": result}
	}
	out.Result, err = Sanitize(object)
	if err != nil {
		out.Error = "Output exceeds the safe limit."
		return out
	}
	out.Output = out.Result
	if !ok {
		out.Output = out.Result["value"]
	}
	return out
}

// PreviewStep strips everything a destination preview does not need. The
// worker resolves team variables itself, and never fetches a secret.
func PreviewStep(n model.Step) (model.Step, error) {
	if n.HTTP == nil {
		return model.Step{}, errors.New("missing HTTP settings")
	}
	h := *n.HTTP
	h.URL, _, _ = strings.Cut(h.URL, "?")
	h.Headers = cloneMasked(h.Headers)
	body, err := Sanitize(map[string]any{"body": h.Body})
	if err != nil {
		return model.Step{}, err
	}
	h.Body = body["body"]
	return model.Step{ID: n.ID, Type: n.Type, HTTP: &h}, nil
}

func resolvePreview(n model.Step, values map[string]any) (map[string]any, error) {
	var target any = n.With
	switch {
	case n.Data != nil:
		target = map[string]any{"source": n.Data.Source, "other": n.Data.Other}
	case n.Integration != nil:
		target = n.Integration.Parameters
	case n.Email != nil:
		msg, err := definition.ResolveEmail(*n.Email, values)
		if err != nil {
			return nil, err
		}
		target = map[string]any{"to": msg.To, "subject": msg.Subject}
		return toObject(target)
	case n.Database != nil:
		target = map[string]any{
			"parameters": n.Database.Parameters,
			"values":     n.Database.Values,
			"filter":     n.Database.Filter,
		}
	case n.File != nil:
		target = map[string]any{"path": n.File.Path, "source_path": n.File.SourcePath}
	case n.Type == "llm":
		target = map[string]any{"model": n.Model, "prompt": n.Prompt}
	case n.If != nil:
		target = map[string]any{"left": n.If.Left, "right": n.If.Right}
	}
	if target == nil {
		return map[string]any{}, nil
	}
	obj, err := toObject(target)
	if err != nil {
		return nil, err
	}
	resolved, err := definition.Resolve(obj, values)
	if err != nil {
		return nil, err
	}
	return toObject(resolved)
}

func toObject(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err = json.Unmarshal(b, &result); err != nil {
		return nil, err
	}
	if result == nil {
		result = map[string]any{}
	}
	return result, nil
}

func cloneMasked(original map[string]string) map[string]string {
	out := make(map[string]string, len(original))
	for k := range original {
		out[k] = "[REDACTED]"
	}
	return out
}

package webhooks

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

type (
	Fields = map[string]any
	Event  struct {
		Input                                                              model.RunInput
		Workflow, Run, Root, Kind, Status, Node, NodeType, Signal, Failure string
		At                                                                 time.Time
		Sequence                                                           int64
		Data, Steps                                                        Fields
		NodeInput, Output, Payload, Files                                  any
		Actor                                                              string
	}
)

func match(
	list []string,
	value string,
) bool {
	return len(list) == 0 || slices.Contains(list, value)
}

func (e Event) matches(h model.Subscription) bool {
	f := h.Filters
	if !h.Enabled || !slices.Contains(h.Events, e.Kind) || !match(f.Nodes, e.Node) ||
		!match(f.Types, e.NodeType) ||
		!match(f.Sources, e.Input.Source) ||
		!match(f.Signals, e.Signal) ||
		!match(f.Errors, e.Failure) {
		return false
	}
	for _, tag := range f.Tags {
		if !slices.Contains(e.Input.Tags, tag) {
			return false
		}
	}
	return true
}

func clean(value any) any {
	switch x := value.(type) {
	case map[string]any:
		//workflowcheck:ignore transformation only, JSON serializes keys in sorted order
		for k, v := range x {
			if definition.IsHeuristicRedactedKey(k) || definition.IsBlockedUnredactedKey(k) ||
				strings.Contains(strings.ToLower(k), "presigned") {
				x[k] = "[redacted]"
			} else {
				x[k] = clean(v)
			}
		}
	case []any:
		for i, v := range x {
			x[i] = clean(v)
		}
	}
	return value
}

func redactedCopy(raw []byte) (any, error) {
	var wire any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&wire); err != nil {
		return nil, err
	}
	return clean(wire), nil
}

func attachments(files any) []Fields {
	out := []Fields{}
	if list, ok := files.([]any); ok {
		for _, v := range list {
			if f, ok := v.(Fields); ok {
				item := Fields{}
				for _, key := range []string{"id", "name", "size_bytes", "content_type", "sha256"} {
					if value, ok := f[key]; ok {
						item[key] = value
					}
				}
				out = append(out, item)
			}
		}
	}
	return out
}

// Subscriptions is shared by the live interpreter and terminal reconciliation.
// Never mutate the pinned definition or leak a draft event to another subscription.
func Subscriptions(in model.RunInput) []model.Subscription {
	subs := append(slices.Clone(in.Definition.Webhooks), in.InheritedHooks...)
	if !in.IsTest && in.Definition.Version > 0 {
		return subs
	}
	// Independent tests of an immutable published child are not draft runs.
	if in.Definition.Version > 0 && in.Source != "child" {
		return nil
	}
	return slices.DeleteFunc(subs, func(s model.Subscription) bool {
		return !s.Enabled || !s.IncludeDraftRuns
	})
}

func (e Event) Jobs() []Job {
	in := e.Input
	d := in.Definition
	var out []Job
	for _, sub := range Subscriptions(in) {
		if !e.matches(sub) {
			continue
		}
		id := fmt.Sprintf(
			"evt_%x",
			sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d/%s", in.TeamID, e.Run, e.Sequence, e.Kind))),
		)
		data := Fields{}
		//workflowcheck:ignore copy only
		for k, v := range e.Data {
			data[k] = v
		}
		run := Fields{
			"workflow_id":        e.Workflow,
			"run_id":             e.Run,
			"root_workflow_id":   e.Root,
			"parent_workflow_id": in.ParentWorkflowID,
			"status":             e.Status,
			"trigger":            in.Source,
			"schedule_id":        in.ScheduleID,
			"is_test":            in.IsTest || d.Version == 0,
		}
		for _, k := range sub.Payload.Include {
			switch k {
			case "workflow_input":
				data["input"] = in.Input
			case "node_input":
				if e.NodeInput != nil {
					data["input"] = e.NodeInput
				}
			case "workflow_output":
				if e.Kind == "run.completed" {
					data["output"] = e.Output
				}
			case "node_output":
				if e.Kind != "run.completed" && e.Output != nil {
					data["output"] = e.Output
				}
			case "signal_payload":
				if strings.HasPrefix(e.Kind, "signal.") {
					data["payload"] = e.Payload
				}
			case "callback_payload":
				if e.Kind == "callback.received" {
					data["payload"] = e.Payload
				}
			case "tags":
				run["tags"] = in.Tags
			case "files":
				data["attachments"] = attachments(e.Files)
			case "actor":
				data["actor"] = e.Actor
				if e.Actor == "" {
					data["actor"] = in.Actor
				}
			}
		}
		var body any = Fields{
			"event_id":       id,
			"event_type":     e.Kind,
			"schema_version": "1.0",
			"occurred_at":    e.At.UTC(),
			"sequence":       e.Sequence,
			"team_id":        in.TeamID,
			"workflow": Fields{
				"definition_id": d.ID,
				"version":       d.Version,
				"name":          d.Name,
				"kind":          d.Kind,
			},
			"execution": run,
			"data":      data,
		}
		if m := in.Metadata; m != nil {
			body.(Fields)["organization_id"] = m.OrgID
			body.(Fields)["project_id"] = m.ProjectID
		}
		j := Job{
			Team:         in.TeamID,
			WorkflowID:   e.Workflow,
			RunID:        e.Run,
			EventID:      id,
			Event:        e.Kind,
			At:           e.At,
			Subscription: sub.ID,
			Destination:  sub.Destination,
			Policy:       sub.Delivery,
		}
		if sub.Payload.Mode == "custom" {
			data["output"] = e.Output
			rawContext, err := json.Marshal(
				Fields{
					"run":   run,
					"event": Fields{"type": e.Kind, "id": id, "data": data},
					"steps": e.Steps,
					"input": in.Input,
				},
			)
			if err == nil {
				var scope any
				scope, err = redactedCopy(rawContext)
				if err == nil {
					body, err = definition.Resolve(sub.Payload.Body, scope.(Fields))
				}
			}
			if err != nil {
				j.Problem = "payload mapping unavailable"
			}
		}
		raw, err := json.Marshal(body)
		if err != nil || len(raw) > 512*1024 {
			j.Problem = "invalid or oversized webhook payload"
		} else {
			// Convert typed values too, without mutating workflow state.
			wire, err := redactedCopy(raw)
			if err != nil {
				j.Problem = "invalid webhook payload"
			} else {
				j.Body, _ = json.Marshal(wire)
			}
		}
		out = append(out, j)
	}
	return out
}

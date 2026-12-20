package model

import (
	"fmt"
	"reflect"
)

type ReviewDraft struct {
	Values map[string]any `json:"values,omitempty"`
	Reason string         `json:"reason,omitempty"`
}

func (g ApprovalGate) Visible(condition *ReviewCondition, values map[string]any) bool {
	if condition == nil {
		return true
	}
	for _, f := range g.Fields {
		if f.Key == condition.Field {
			value, ok := values[f.Key]
			if f.ReadOnly {
				value, ok = f.Value, true
			}
			if !ok {
				return false
			}
			if condition.Test == "checked" {
				return value == true
			}
			return !reflect.DeepEqual(value, f.Value)
		}
	}
	return false
}

// Answers validates submitted keys and returns only visible fields. Read-only values come from the
// gate.
func (g ApprovalGate) Answers(
	values map[string]any,
	partial bool,
) (map[string]any, []string, error) {
	answers := map[string]any{}
	changed := []string{}
	known := map[string]bool{}
	for _, f := range g.Fields {
		known[f.Key] = true
		if !g.Visible(f.When, values) {
			continue
		}
		v, ok := values[f.Key]
		if f.ReadOnly {
			if ok && !reflect.DeepEqual(v, f.Value) {
				return nil, nil, fmt.Errorf("%s is read-only", f.Key)
			}
			v, ok = f.Value, true
		}
		if !ok {
			if !partial && !f.Optional {
				return nil, nil, fmt.Errorf("%s is required", f.Key)
			}
			continue
		}
		if !f.Accepts(v) {
			return nil, nil, fmt.Errorf("invalid value for %s", f.Key)
		}
		answers[f.Key] = v
		if f.Value != nil && !reflect.DeepEqual(v, f.Value) {
			changed = append(changed, f.Key)
		}
	}
	for key := range values {
		if !known[key] {
			return nil, nil, fmt.Errorf("unknown review field")
		}
	}
	return answers, changed, nil
}

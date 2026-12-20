package model

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	WebhookEvents = []string{
		"run.started",
		"run.completed",
		"run.failed",
		"run.cancelled",
		"run.terminated",
		"run.timed_out",
		"run.paused",
		"run.resumed",
		"node.scheduled",
		"node.started",
		"node.completed",
		"node.failed",
		"signal.received",
		"signal.handler_completed",
		"signal.handler_failed",
		"callback.waiting",
		"callback.received",
		"child.completed",
		"child.failed",
	}
	WebhookFields = []string{
		"workflow_input",
		"workflow_output",
		"node_input",
		"node_output",
		"tags",
		"signal_payload",
		"callback_payload",
		"files",
		"actor",
	}
)

type Subscription struct {
	ID               string      `json:"id"`
	Name             string      `json:"name,omitempty"`
	Destination      string      `json:"destination_id"`
	Enabled          bool        `json:"enabled"`
	IncludeDraftRuns bool        `json:"include_draft_runs,omitempty"`
	Events           []string    `json:"events"`
	Scope            string      `json:"scope,omitempty"`
	Filters          HookFilters `json:"filters,omitzero"`
	Payload          HookPayload `json:"payload,omitzero"`
	Delivery         HookPolicy  `json:"delivery,omitzero"`
}
type HookPolicy struct {
	Inherit       bool `json:"inherit_defaults,omitempty"`
	Attempts      int  `json:"maximum_attempts,omitempty"`
	Timeout       int  `json:"timeout_seconds,omitempty"`
	Age           int  `json:"max_age_hours,omitempty"`
	RetryConflict bool `json:"retry_conflict,omitempty"`
}
type HookFilters struct {
	Nodes   []string `json:"node_ids,omitempty"`
	Types   []string `json:"node_types,omitempty"`
	Signals []string `json:"signal_names,omitempty"`
	Sources []string `json:"sources,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Errors  []string `json:"error_types,omitempty"`
}
type HookPayload struct {
	Mode    string         `json:"mode,omitempty"`
	Include []string       `json:"include,omitempty"`
	Body    map[string]any `json:"body,omitempty"`
}

var (
	hookID        = regexp.MustCompile("^[a-z][a-z0-9-]{0,63}$")
	DestinationID = regexp.MustCompile("^wh_[a-z0-9-]{1,64}$")
)

func (p HookPolicy) Valid() bool {
	return p.Attempts >= 0 && p.Attempts <= 30 && p.Timeout >= 0 && p.Timeout <= 60 && p.Age >= 0 &&
		p.Age <= 72
}

var hookRef = regexp.MustCompile(`\$\{([^}]*)\}`)

func ValidateHooks(subs []Subscription, nodes map[string]bool) error {
	if len(subs) > 20 {
		return fmt.Errorf("maximum 20 webhook subscriptions")
	}
	seen := map[string]bool{}
	for _, s := range subs {
		if !hookID.MatchString(s.ID) || seen[s.ID] || len(s.Name) > 120 ||
			!DestinationID.MatchString(s.Destination) ||
			len(s.Events) == 0 ||
			!s.Delivery.Valid() ||
			!slices.Contains([]string{"", "self", "children", "tree"}, s.Scope) {
			return fmt.Errorf("invalid webhook subscription or duplicate id %q", s.ID)
		}
		seen[s.ID] = true
		for i, k := range s.Events {
			if !slices.Contains(WebhookEvents, k) || slices.Contains(s.Events[:i], k) {
				return fmt.Errorf("unknown or duplicate webhook event %q", k)
			}
		}
		for _, n := range s.Filters.Nodes {
			if s.Scope != "children" && s.Scope != "tree" && !nodes[n] {
				return fmt.Errorf("unknown webhook node %q", n)
			}
		}
		for _, k := range s.Payload.Include {
			if !slices.Contains(WebhookFields, k) {
				return fmt.Errorf("invalid webhook field %q", k)
			}
		}
		p := s.Payload
		if !slices.Contains([]string{"", "standard", "custom"}, p.Mode) ||
			(p.Mode == "custom") != (p.Body != nil) {
			return fmt.Errorf("custom webhook payload requires a JSON object")
		}
		if p.Body == nil {
			continue
		}
		raw, _ := json.Marshal(p.Body)
		if strings.Contains(hookRef.ReplaceAllString(string(raw), ""), "${") {
			return fmt.Errorf("unfinished webhook expression")
		}
		for _, match := range hookRef.FindAllSubmatch(raw, -1) {
			path := string(match[1])
			if !regexp.MustCompile(
				`^(input|event\.(type|id|data)|run\.(workflow_id|root_workflow_id|run_id|is` +
					`_test)|steps\.[a-z0-9-]+\.output)(\.[a-zA-Z0-9_-]+)*$`,
			).
				MatchString(path) {
				return fmt.Errorf("unsupported webhook expression %q", path)
			}
			for _, kind := range s.Events {
				if strings.HasPrefix(path, "event.data.node") &&
					!strings.HasPrefix(kind, "node.") &&
					!strings.HasPrefix(kind, "child.") &&
					!strings.HasPrefix(kind, "callback.") ||
					strings.HasPrefix(path, "event.data.output") &&
						!strings.HasSuffix(kind, ".completed") {
					return fmt.Errorf("event %s does not expose %s", kind, path)
				}
			}
		}
	}
	return nil
}

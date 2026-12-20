package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sort"

	"github.com/itsneel/runloom/workflows/internal/authoring"
	"github.com/itsneel/runloom/workflows/internal/mcp"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/strictjson"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

func (c mcpCall) webhook() (any, error) {
	a := c.a
	const targets = "webhook-destinations"
	deliveries := "webhook-deliveries?run_id=" + url.QueryEscape(a.Run)
	if c.tool.Name == "list_webhook_events" {
		return map[string]any{
			"events": model.WebhookEvents,
			"run_failed": "Standard run.failed events include data.failure with error_code," +
				" a safe message and step_id when known. For custom payloads map " +
				"${event.data.failure} on a run.failed subscription.",
			"fields": model.WebhookFields,
			"draft_delivery": "Off by default. Set include_draft_runs to true on an enabled " +
				"subscription only when real requests during draft runs are intended.",
			"example": model.Subscription{
				ID:          "notify",
				Enabled:     true,
				Destination: "wh_replace-with-returned-id",
				Events:      []string{"run.completed", "run.failed"},
			},
		}, nil
	}
	if !webhooks.Settings().Enabled {
		return nil, access.ErrForbidden
	}
	if c.tool.Name == "list_webhook_destinations" {
		return c.s.webhookNames(c.ctx), nil
	}
	// Delivery operations and destination management are outside project/service grants.
	if c.id.Project != "" || c.id.Client != "" {
		return nil, access.ErrForbidden
	}
	switch c.tool.Name {
	case "list_webhook_deliveries":
		return c.studio("GET", deliveries+"&offset="+url.QueryEscape(a.After), nil)
	case "get_webhook_delivery":
		if a.Name == "" {
			return nil, errors.New("delivery ID required")
		}
		return c.studio("GET", deliveries+"&id="+url.QueryEscape(a.Name), nil)
	case "replay_webhook_delivery", "retry_webhook_delivery":
		action := "retry"
		if c.tool.Name == "replay_webhook_delivery" {
			action = "replay"
			if a.Key == "" {
				return nil, errors.New("supply a replay UUID")
			}
		}
		return c.studio(
			"POST",
			deliveries,
			map[string]any{"action": action, "ids": []string{a.Name}, "request_id": a.Key},
		)
	}
	if c.tool.Name != "create_webhook_destination" && !model.DestinationID.MatchString(a.Name) {
		return nil, errors.New("invalid destination ID")
	}
	switch c.tool.Name {
	case "test_webhook_destination":
		return c.studio("POST", targets+"/"+a.Name+"/test", nil)
	case "get_webhook_destination":
		ts, _, e := webhooks.Targets(c.ctx, c.s.modules)
		t, ok := ts[a.Name]
		if e != nil || !ok {
			return nil, errors.New("destination unavailable")
		}
		return t.Destination, nil
	case "create_webhook_destination", "update_webhook_destination":
		var d webhooks.Destination
		if strictjson.CheckAs[webhooks.Destination](a.Value) != nil ||
			json.Unmarshal(a.Value, &d) != nil {
			return nil, errors.New("invalid destination, use named credentials only")
		}
		method, path := "POST", targets
		if c.tool.Name == "update_webhook_destination" {
			method = "PUT"
			path += "/" + a.Name
		}
		raw, e := c.studio(method, path, d)
		if e != nil {
			return nil, e
		}
		var out struct {
			Destination webhooks.Destination `json:"destination"`
		}
		if json.Unmarshal(raw, &out) != nil {
			return nil, errors.New("destination response unavailable")
		}
		return out, nil
	}
	return nil, access.ErrForbidden
}

func allowHookPayload(r *http.Request) bool {
	id, ok := r.Context().Value(mcpIdentityKey{}).(mcp.Identity)
	return !ok || slices.Contains(id.Permissions, "runs:read")
}

func (s *Server) webhookNames(ctx context.Context) []authoring.WebhookName {
	if !webhooks.Settings().Enabled || s.modules.HookStorage == nil {
		return nil
	}
	ts, _, err := webhooks.Targets(ctx, s.modules)
	if err != nil {
		return nil
	}
	out := []authoring.WebhookName{}
	for _, t := range ts {
		out = append(out, authoring.WebhookName{ID: t.ID, Name: t.Name, Status: t.Status})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

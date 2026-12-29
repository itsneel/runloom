package activities

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

// DebugLive is used only by an authorized debug activity, never by Preview.
type DebugLive struct {
	Preview DebugPreview
	HTTP    *HTTP
}

// DebugLiveResult intentionally excludes provider text, headers and error details.
type DebugLiveResult struct {
	Preview map[string]any `json:"preview"`
	Result  map[string]any `json:"result,omitempty"`
	Status  string         `json:"status"`
	Error   string         `json:"error,omitempty"`
}

// DebugLiveEligible checks the supported request shape and the complete URL.
// The caller must separately verify consent for this actor, snapshot and occurrence.
func DebugLiveEligible(step model.Step, expectedURL string) bool {
	h := step.HTTP
	if step.Type != "http" || h == nil || h.URL != expectedURL ||
		!strings.HasPrefix(h.URL, "https://") || strings.ContainsAny(h.URL, "?#{}\\") ||
		h.OAuthConnection != "" || len(h.SecretHeaders) > 0 || len(h.UnredactedKeys) > 0 ||
		(step.Retry != nil && step.Retry.MaximumAttempts != 1) ||
		(step.TimeoutSeconds != nil && (*step.TimeoutSeconds < 1 ||
			*step.TimeoutSeconds > model.MaxHTTPTimeoutSeconds)) ||
		definition.ValidateHTTPTemplate(h) != nil {
		return false
	}
	def := model.Definition{Steps: []model.Step{{Type: "http", HTTP: h}}}
	return definition.EnvironmentRequest(def, nil) == nil
}

// Run sends at most one request. Once Call begins, treat any error as uncertain
// because a provider may already have accepted a write before an error surfaced.
func (a DebugLive) Run(
	ctx context.Context, in DebugPreviewInput, expectedURL string,
) (DebugLiveResult, error) {
	// Dispatch failures are terminal results. Returning a provider error to
	// Temporal could expose its contents or trigger a second request.
	return a.dispatch(ctx, in, expectedURL), nil
}

func (a DebugLive) dispatch(
	ctx context.Context, in DebugPreviewInput, expectedURL string,
) DebugLiveResult {
	blocked := DebugLiveResult{
		Status: "blocked", Preview: map[string]any{"sent": false},
		Error: "The request does not match a supported live action.",
	}
	if a.HTTP == nil || !DebugLiveEligible(in.Step, expectedURL) {
		return blocked
	}
	check, err := a.Preview.Run(ctx, in)
	if err != nil || check.Status != "passed" {
		blocked.Preview = check.Preview
		blocked.Error = "The worker could not verify this request for live dispatch."
		return blocked
	}
	blocked.Preview = check.Preview
	blocked.Error = "Supply synthetic request values before sending."
	// Mask before interpolation so a sensitive source cannot be renamed
	// into a harmless-looking header or body field.
	values := safeDebugValues(in.Values)
	h := *in.Step.HTTP
	h.Headers, err = definition.ResolveHeaders(h.Headers, values)
	if err != nil {
		return blocked
	}
	h.Body, err = definition.Resolve(h.Body, values)
	if err != nil || !reflect.DeepEqual(h.Body, maskDebugBody(h.Body)) {
		return blocked
	}
	raw, err := json.Marshal(h)
	if err != nil || strings.Contains(string(raw), debugMask) || ctx.Err() != nil {
		return blocked
	}
	timeout := 30
	if in.Step.TimeoutSeconds != nil {
		timeout = *in.Step.TimeoutSeconds
	}
	delete(check.Preview, "sent")
	response, err := a.HTTP.Call(ctx, model.HTTPActivityInput{
		TeamID: in.TeamID, Request: h, TimeoutSeconds: timeout,
	})
	if err != nil {
		return DebugLiveResult{
			Status: "uncertain", Preview: check.Preview,
			Error: "Delivery is uncertain. Check the provider before trying again.",
		}
	}
	check.Preview["sent"] = true
	// Even fields with innocuous names may echo sensitive provider data.
	return DebugLiveResult{
		Status: "completed", Preview: check.Preview,
		Result: map[string]any{"status_code": response["status_code"], "body": debugMask},
	}
}

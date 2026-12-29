package activities

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"go.temporal.io/sdk/temporal"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/outboundhttp"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
)

// DebugPreviewName is registered only on the debug worker.
const DebugPreviewName = "runloom.internal.debug_preview"

const debugMask = "[REDACTED]"

var previewPathSegment = regexp.MustCompile(`^([a-z][a-z_-]{0,23}|v[0-9]{1,3})$`)

// DebugPreviewInput contains a template and sanitized evaluation context.
// The caller supplies no credentials, environment snapshot or destination grants.
type DebugPreviewInput struct {
	TeamID string         `json:"teamId"`
	Step   model.Step     `json:"step"`
	Values map[string]any `json:"values"`
}

// DebugPreviewResult is safe to persist in the debug workflow history.
type DebugPreviewResult struct {
	Preview map[string]any `json:"preview"`
	Status  string         `json:"status"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
}

// DebugPreview deliberately has no HTTP client, vault or OAuth manager.
type DebugPreview struct {
	PrivateCredential func(
		context.Context, string, string, string,
	) (privatehttp.Credential, error)
	Policy          outboundhttp.Policy
	LoadEnvironment func(context.Context, string, model.EnvironmentRequest) (map[string]any, error)
}

// DebugTaskQueue isolates previews from ordinary workers during upgrades.
func DebugTaskQueue(queue string) string { return queue + "-debug" }

// Run checks the destination even when body or header input is unavailable.
func (a DebugPreview) Run(ctx context.Context, in DebugPreviewInput) (DebugPreviewResult, error) {
	preview := map[string]any{"sent": false}
	finish := func(status, code, message string) (DebugPreviewResult, error) {
		return DebugPreviewResult{
			Preview: preview,
			Status:  status,
			Code:    code,
			Message: message,
		}, nil
	}
	template := in.Step.HTTP
	if in.TeamID == "" || in.Step.Type != "http" ||
		definition.ValidateHTTPTemplate(template) != nil {
		return finish(
			"blocked",
			"invalid_request",
			"Check the External API request and URL settings.",
		)
	}
	preview["method"] = template.Method
	preview["redacted"] = true
	base := definition.HTTPBaseVariable(template.URL)
	if base != "" {
		preview["variable"] = base
	}
	values, err := a.contextValues(ctx, in)
	if err != nil {
		var appErr *temporal.ApplicationError
		if errors.Is(err, definition.ErrMissingEnvironment) ||
			(errors.As(err, &appErr) && appErr.Type() == "InvalidEnvironment") {
			return finish(
				"blocked",
				"invalid_variable",
				"Check the required team variables and base URL.",
			)
		}
		return finish(
			"unverified",
			"environment_unavailable",
			"Could not check the team variables.",
		)
	}
	resolved, err := definition.Resolve(template.URL, values)
	if err != nil {
		return finish("unverified", "missing_input", "Supply the missing URL input.")
	}
	raw, ok := resolved.(string)
	if _, err := definition.HTTPOrigin(raw); !ok || err != nil || len(raw) > 8192 {
		return finish("blocked", "invalid_url", "Check the resolved URL scheme, host and port.")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return finish("blocked", "invalid_url", "Check the resolved URL.")
	}
	preview["url"] = maskedPreviewURL(template.URL, base, u)
	request := *template
	request.URL = raw
	input := model.HTTPActivityInput{TeamID: in.TeamID, BaseVariable: base, Request: request}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	policy := a.Policy
	policy.AuthenticatedHost = a.previewHost(ctx, input)
	_, policyErr := policy.ResolveDestination(ctx, input, net.JoinHostPort(u.Hostname(), port))
	// Request resolution is independent of policy. A missing sample must never
	// hide a confirmed denial, and a denial still permits a masked preview.
	status, code, message := previewRequest(request, values, preview)
	switch {
	case errors.Is(policyErr, outboundhttp.ErrPrivateDestination):
		preview["destination"] = "non-public"
		message = "The destination is not public. Choose an allowed destination."
		if base != "" {
			message = "Private access is not permitted for " + base +
				". Check the allowed host and configure authentication only on the URL variable."
		}
		return finish("blocked", "private_destination", message)
	case status != "passed":
		return finish(status, code, message)
	case errors.Is(policyErr, outboundhttp.ErrDNSLookup):
		return finish(
			"unverified",
			"dns_unavailable",
			"The worker could not resolve the destination.",
		)
	case policyErr != nil:
		return finish(
			"unverified",
			"policy_unavailable",
			"The worker could not check destination access.",
		)
	default:
		return finish(
			"passed",
			"destination_allowed",
			"Destination allowed. No HTTP request was sent.",
		)
	}
}

// previewHost checks only the team credential reference. The live sender must
// still resolve and validate the token before opening a connection.
func (a DebugPreview) previewHost(ctx context.Context, in model.HTTPActivityInput) string {
	h := in.Request
	if !privatehttp.Protected(h.URL) || in.BaseVariable == "" || a.PrivateCredential == nil ||
		ConflictsWithPrivateAuth(h) {
		return ""
	}
	host := privatehttp.Host(h.URL)
	ref, err := a.PrivateCredential(ctx, in.TeamID, in.BaseVariable, host)
	if err != nil || !ref.Valid() {
		return ""
	}
	return host
}

// ConflictsWithPrivateAuth detects node authentication that the live sender
// rejects when authentication belongs to the team URL variable.
func ConflictsWithPrivateAuth(h model.HTTPRequest) bool {
	conflicts := func(name string) bool {
		return strings.EqualFold(name, "Authorization") || strings.EqualFold(name, "X-API-Key")
	}
	for name := range h.Headers {
		if conflicts(name) {
			return true
		}
	}
	for name := range h.SecretHeaders {
		if conflicts(name) {
			return true
		}
	}
	return h.OAuthConnection != ""
}

func (a DebugPreview) contextValues(
	ctx context.Context,
	in DebugPreviewInput,
) (map[string]any, error) {
	values := maps.Clone(in.Values)
	if values == nil {
		values = map[string]any{}
	}
	delete(values, "env")
	def := model.Definition{Steps: []model.Step{{Type: "http", HTTP: in.Step.HTTP}}}
	req := definition.EnvironmentRequest(def, nil)
	if req != nil {
		if a.LoadEnvironment == nil {
			return nil, errors.New("team environment unavailable")
		}
		req.MaxBytes = definition.MaxDefinitionBytes
		env, err := a.LoadEnvironment(ctx, in.TeamID, *req)
		if err != nil {
			return nil, err
		}
		values["env"] = env
	}
	return values, nil
}

func previewRequest(h model.HTTPRequest, values, preview map[string]any) (string, string, string) {
	headers := map[string]string{}
	for name := range h.Headers {
		headers[name] = debugMask
	}
	for name := range h.SecretHeaders {
		headers[name] = debugMask
	}
	if h.OAuthConnection != "" {
		headers["Authorization"] = debugMask
	}
	preview["headers"] = headers
	var err error
	h.Headers, err = definition.ResolveHeaders(h.Headers, values)
	if err != nil {
		return "unverified", "missing_input", "Check the HTTP header inputs."
	}
	h.SecretHeaders, err = definition.ResolveSecretHeaders(h.SecretHeaders, values)
	if errors.Is(err, definition.ErrSecretNotAllowed) {
		return "blocked", "secret_not_allowed", "The selected credential is not allowed."
	}
	if err != nil {
		return "unverified", "missing_input", "Check the secret header selection."
	}
	if definition.ValidateHTTP(&h) != nil {
		return "blocked", "invalid_request", "Check the resolved request settings."
	}
	body, err := definition.Resolve(h.Body, values)
	if err != nil {
		return "unverified", "missing_input", "Supply the missing request body input."
	}
	raw, err := json.Marshal(body)
	if err != nil || len(raw) > 256*1024 {
		return "blocked", "invalid_body", "The JSON request body is invalid or exceeds 256 KiB."
	}
	// Never render from the environment-bearing context, including references
	// nested in arrays or interpolated into otherwise innocuous strings.
	safe := safeDebugValues(values)
	display, err := definition.Resolve(maskDebugBody(h.Body), safe)
	if err != nil || len(raw) > 16*1024 {
		preview["body"] = debugMask
		preview["truncated"] = true
	} else {
		preview["body"] = maskDebugBody(display)
	}
	return "passed", "", ""
}

func safeDebugValues(values map[string]any) map[string]any {
	safe := maps.Clone(values)
	delete(safe, "env")
	for key, value := range safe {
		safe[key] = maskDebugBody(value)
	}
	return safe
}

func maskDebugBody(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			lower := strings.ToLower(key)
			if definition.IsHeuristicRedactedKey(key) || definition.IsBlockedUnredactedKey(key) ||
				strings.Contains(lower, "attachment") || strings.Contains(lower, "base64") {
				out[key] = debugMask
			} else {
				out[key] = maskDebugBody(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = maskDebugBody(item)
		}
		return out
	case string:
		if strings.Contains(v, "${env.") || strings.Contains(v, "${env}") ||
			strings.Contains(v, "://") || strings.HasPrefix(strings.ToLower(v), "bearer ") {
			return debugMask
		}
	}
	return value
}

// Keep literal routes visible, without returning environment-derived paths,
// dynamic identifiers, IP literals, query values or credentials in path segments.
func maskedPreviewURL(template, base string, resolved *url.URL) string {
	origin := "${env." + base + "}"
	suffix := strings.TrimPrefix(template, origin)
	if base == "" {
		origin = resolved.Scheme + "://" + resolved.Host
		if _, err := netip.ParseAddr(resolved.Hostname()); err == nil {
			origin = resolved.Scheme + "://" + debugMask
		}
		_, tail, _ := strings.Cut(template, "://")
		suffix = ""
		if idx := strings.IndexAny(tail, "/?"); idx >= 0 {
			suffix = tail[idx:]
		}
	}
	path, _, hasQuery := strings.Cut(suffix, "?")
	parts := strings.Split(path, "/")
	sensitive := false
	for i, part := range parts {
		if part == "" {
			continue
		}
		marker := definition.IsBlockedUnredactedKey(part) || definition.IsHeuristicRedactedKey(part)
		if sensitive || marker || !previewPathSegment.MatchString(part) {
			parts[i] = debugMask
		}
		sensitive = marker
	}
	out := origin + strings.Join(parts, "/")
	if hasQuery {
		out += "?" + debugMask
	}
	if len(out) > 2048 {
		return origin + "/…"
	}
	return out
}

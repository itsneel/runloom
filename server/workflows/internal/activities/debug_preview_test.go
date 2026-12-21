package activities

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/outboundhttp"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
)

func TestDebugPreviewPrivateVariable(t *testing.T) {
	const host = "payments.internal.example"
	t.Setenv(privatehttp.HostsKey, `["payments.internal.example"]`)
	var dnsCount int
	activity := DebugPreview{
		LoadEnvironment: func(
			_ context.Context, team string, req model.EnvironmentRequest,
		) (map[string]any, error) {
			require.Equal(t, "team", team)
			return definition.SnapshotEnvironment(req, map[string]any{
				"PAYMENTS": "https://" + host + "/private-path",
				"SHOP":     "private-value",
			})
		},
		Policy: outboundhttp.Policy{
			LookupNetIP: func(_ context.Context, _, name string) ([]netip.Addr, error) {
				require.Equal(t, host, name)
				dnsCount++
				return []netip.Addr{netip.MustParseAddr("10.0.2.8")}, nil
			},
		},
	}
	h := model.HTTPRequest{
		URL:     "${env.PAYMENTS}/charge?ref=hidden-query",
		Method:  "POST",
		Headers: map[string]string{"X-Shop": "${env.SHOP}"},
		SecretHeaders: map[string]model.SecretHeader{
			"Authorization": {Prefix: "Bearer ", Secret: "payment-credential"},
		},
		Body: map[string]any{
			"amount":      "${input.amount}",
			"notes":       "ref=${input.password}",
			"customer":    "${input.customer}",
			"description": "shop-${env.SHOP}",
		},
	}
	vals := map[string]any{
		"amount":   23,
		"password": "hidden-plaintext",
		"customer": []any{map[string]any{
			"privateKey": "hidden-key", "sessionId": "hidden-session", "attachment": "hidden-file",
		}},
	}
	in := DebugPreviewInput{
		TeamID: "team", Step: model.Step{Type: "http", HTTP: &h},
		Values: map[string]any{
			"input": vals, "env": map[string]any{"PAYMENTS": "https://other.example"},
		},
	}
	preview, err := activity.Run(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, "blocked", preview.Status)
	require.Equal(t, "private_destination", preview.Code)
	require.Contains(t, preview.Message, "PAYMENTS")
	require.Equal(t, "PAYMENTS", preview.Preview["variable"])
	require.Equal(t, "${env.PAYMENTS}/charge?[REDACTED]", preview.Preview["url"])
	require.Equal(t, "POST", preview.Preview["method"])
	require.Equal(t, false, preview.Preview["sent"])
	require.Equal(t, true, preview.Preview["redacted"])
	raw, err := json.Marshal(preview)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"amount":23`)
	require.Contains(t, string(raw), `"Authorization":"[REDACTED]"`)
	for _, hidden := range []string{
		host, "10.0.2.8", "hidden-", "private-value", "private-path", "payment-credential",
	} {
		require.NotContains(t, string(raw), hidden)
	}
	delete(vals, "amount")
	preview, err = activity.Run(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, "private_destination", preview.Code)
	activity.PrivateCredential = func(
		_ context.Context, team, name, destination string,
	) (privatehttp.Credential, error) {
		require.Equal(t, "team", team)
		require.Equal(t, "PAYMENTS", name)
		require.Equal(t, host, destination)
		return privatehttp.Credential{Method: "bearer", Secret: "private-token"}, nil
	}
	preview, err = activity.Run(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, "private_destination", preview.Code, "conflicting Authorization header")
	h.SecretHeaders = nil
	preview, err = activity.Run(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, "unverified", preview.Status)
	vals["amount"] = 23
	preview, err = activity.Run(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, "passed", preview.Status)
	raw, err = json.Marshal(preview)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "private-token")
	t.Setenv(privatehttp.HostsKey, "[]")
	preview, err = activity.Run(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, "private_destination", preview.Code)
	require.Equal(t, 6, dnsCount)
}

func TestDebugPreviewInvalidOrUnavailable(t *testing.T) {
	h := model.HTTPRequest{URL: "https://example.org/path?ref=hidden-query", Method: "GET"}
	in := DebugPreviewInput{TeamID: "team", Step: model.Step{Type: "http", HTTP: &h}}
	var ips []netip.Addr
	activity := DebugPreview{Policy: outboundhttp.Policy{
		LookupNetIP: func(_ context.Context, _, name string) ([]netip.Addr, error) {
			require.Equal(t, "example.org", name)
			return ips, nil
		},
	}}
	check := func(status string) DebugPreviewResult {
		t.Helper()
		result, err := activity.Run(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, status, result.Status)
		raw, err := json.Marshal(result)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "hidden")
		return result
	}
	check("unverified")
	ips = []netip.Addr{netip.MustParseAddr("8.8.8.8")}
	check("passed")
	h.URL = "https://example.org/v1/token/hidden/charge/${input.id}?test=hidden"
	in.Values = map[string]any{"input": map[string]any{"id": "hidden-id"}}
	require.Equal(t,
		"https://example.org/v1/[REDACTED]/[REDACTED]/charge/[REDACTED]?[REDACTED]",
		check("passed").Preview["url"],
	)
	h.Body = strings.Repeat("x", 64*1024)
	require.Equal(t, true, check("passed").Preview["truncated"])
	h.Body = strings.Repeat("x", 256*1024)
	check("blocked")
	h.Body = nil
	h.URL = "https://user:hidden@example.org"
	check("blocked")
	h.URL = "https://example.org:8443"
	check("blocked")
	h.URL = "${input.url}/charge"
	check("blocked")
	h.URL = "https://example.org/${input.item}"
	check("unverified")
	h.URL = "${env.BASE}/hidden"
	check("unverified")
	activity.LoadEnvironment = func(
		context.Context, string, model.EnvironmentRequest,
	) (map[string]any, error) {
		return nil, errors.New("hidden backend error")
	}
	check("unverified")
	in.Step.Type = "other"
	check("blocked")
}

func TestDebugPreviewLiteralPrivateIP(t *testing.T) {
	in := DebugPreviewInput{TeamID: "team", Step: model.Step{
		Type: "http", HTTP: &model.HTTPRequest{URL: "https://10.0.1.9/charge", Method: "POST"},
	}}
	result, err := (DebugPreview{}).Run(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, "blocked", result.Status)
	raw, err := json.Marshal(result)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "10.0.1.9")
}

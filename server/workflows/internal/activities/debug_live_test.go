package activities

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/outboundhttp"
)

func TestDebugLiveExactDestinationOnly(t *testing.T) {
	const endpoint = "https://payments.example.test/v1/charge"
	h := model.HTTPRequest{
		URL: endpoint, Method: "POST", Body: map[string]any{"amount": "${input.amount}"},
		Headers: map[string]string{"X-Order": "${input.order}"},
	}
	in := DebugPreviewInput{
		TeamID: "shop",
		Step:   model.Step{Type: "http", HTTP: &h},
		Values: map[string]any{"input": map[string]any{"amount": 42, "order": "synthetic-order"}},
	}
	ip := netip.MustParseAddr("8.8.4.4")
	var calls int
	var timeout bool
	sender := DebugLive{
		Preview: DebugPreview{Policy: outboundhttp.Policy{
			LookupNetIP: func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{ip}, nil
			},
		}},
		HTTP: &HTTP{
			client: &http.Client{
				Transport: httpTransport(func(r *http.Request) (*http.Response, error) {
					calls++
					require.Equal(t, endpoint, r.URL.String())
					require.Equal(t, "POST", r.Method)
					require.Equal(t, "synthetic-order", r.Header.Get("X-Order"))
					data, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					require.JSONEq(t, `{"amount":42}`, string(data))
					if timeout {
						return nil, context.DeadlineExceeded
					}
					return &http.Response{
						StatusCode: 200,
						Header:     make(http.Header),
						Body: io.NopCloser(
							strings.NewReader(`{"message":"private-echo","token":"private-key"}`),
						),
					}, nil
				}),
			},
		},
	}
	check := func(grant, status string, wantCalls int) DebugLiveResult {
		t.Helper()
		result, err := sender.Run(t.Context(), in, grant)
		require.NoError(t, err)
		require.Equal(t, status, result.Status)
		require.Equal(t, wantCalls, calls)
		raw, err := json.Marshal(result)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "private-")
		require.NotContains(t, string(raw), "synthetic-order")
		return result
	}
	check("", "blocked", 0)
	check(endpoint+"/changed", "blocked", 0)
	check("https://other.example.test/v1/charge", "blocked", 0)
	ip = netip.MustParseAddr("10.0.1.9")
	check(endpoint, "blocked", 0)
	ip = netip.MustParseAddr("8.8.4.4")
	in.Step.Retry = &model.RetryPolicy{MaximumAttempts: 2}
	check(endpoint, "blocked", 0)
	in.Step.Retry = nil
	h.OAuthConnection = "shop"
	check(endpoint, "blocked", 0)
	h.OAuthConnection = ""
	h.SecretHeaders = map[string]model.SecretHeader{"Authorization": {Secret: "shop"}}
	check(endpoint, "blocked", 0)
	h.SecretHeaders = nil
	h.Body = "${env.CUSTOMER}"
	check(endpoint, "blocked", 0)
	h.Body = "${input.missing}"
	check(endpoint, "blocked", 0)
	h.Body = map[string]any{"amount": "${input.amount}"}
	in.Values["input"] = map[string]any{
		"amount": 42, "order": "synthetic-order", "password": "synthetic-order",
	}
	h.Headers["X-Order"] = "${input.password}"
	check(endpoint, "blocked", 0)
	h.Headers["X-Order"] = "${input.order}"
	for _, url := range []string{
		"http://localhost:8090/charge",
		endpoint + "?key=private-query", endpoint + "/${input.amount}",
	} {
		h.URL = url
		check(url, "blocked", 0)
	}
	h.URL = endpoint
	sent := check(endpoint, "completed", 1)
	require.Equal(t, 200, sent.Result["status_code"])
	require.Equal(t, true, sent.Preview["sent"])
	timeout = true
	uncertain := check(endpoint, "uncertain", 2)
	require.NotEmpty(t, uncertain.Error)
	require.Empty(t, uncertain.Result)
	require.NotContains(t, uncertain.Preview, "sent")
}

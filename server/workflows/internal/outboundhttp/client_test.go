package outboundhttp

import (
	"net/http"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestAuthenticatedHostIsExactAndOnlyAcceptsOrdinaryPrivateAddresses(t *testing.T) {
	input := model.HTTPActivityInput{
		Request: model.HTTPRequest{URL: "https://events.internal.example/receiver"},
	}
	const host = "events.internal.example"
	check := func(policy Policy, addr string) error {
		return policy.CheckDestination(
			t.Context(),
			input,
			host,
			[]netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr(addr)},
		)
	}
	require.NoError(t, check(Policy{}, "8.8.4.4"))
	require.Error(t, check(Policy{}, "10.0.0.7"))
	require.Error(t, check(Policy{AuthenticatedHost: "other.internal.example"}, "10.0.0.7"))
	t.Setenv("RUNLOOM_PRIVATE_HTTP_HOSTS", `["events.internal.example"]`)
	policy := Policy{AuthenticatedHost: host}
	require.NoError(t, check(policy, "10.0.0.7"))
	for _, addr := range []string{"127.0.0.1", "169.254.169.254", "::1", "fd00:ec2::254"} {
		require.Error(t, check(policy, addr))
	}
}

func TestResponseHeaderBudget(t *testing.T) {
	for _, seconds := range []int{1, 30, 120, 300, 301, 900} {
		c := (Policy{}).Client(model.HTTPActivityInput{TimeoutSeconds: seconds})
		tr := c.Transport.(*http.Transport)
		require.Equal(t, time.Duration(seconds)*time.Second, tr.ResponseHeaderTimeout)
		require.Equal(t, c.Timeout, tr.ResponseHeaderTimeout)
		require.Equal(t, 10*time.Second, tr.TLSHandshakeTimeout)
	}
	other := (Policy{}).Client(model.HTTPActivityInput{})
	require.Equal(t, 30*time.Second, other.Transport.(*http.Transport).ResponseHeaderTimeout)
	require.Equal(t, 300*time.Second, other.Timeout)
}

func TestPrivateHostNeedsBothOperatorPolicyAndAuthentication(t *testing.T) {
	const host = "events.internal.example"
	input := model.HTTPActivityInput{
		Request: model.HTTPRequest{URL: "https://" + host + "/receive"},
	}
	private := []netip.Addr{netip.MustParseAddr("10.11.12.13")}
	admin := Policy{AuthenticatedHost: host}
	for _, raw := range []string{"", "[]", "null", "invalid", `["other.example"]`} {
		t.Setenv("RUNLOOM_PRIVATE_HTTP_HOSTS", raw)
		require.Error(t, admin.CheckDestination(t.Context(), input, host, private))
		require.NoError(t, (Policy{}).CheckDestination(
			t.Context(), input, host, []netip.Addr{netip.MustParseAddr("8.8.8.8")},
		))
	}
	t.Setenv("RUNLOOM_PRIVATE_HTTP_HOSTS", `["events.internal.example"]`)
	require.Error(t, (Policy{}).CheckDestination(t.Context(), input, host, private))
	require.Error(t, admin.CheckDestination(t.Context(), input, "other.example", private))
	require.Error(t, admin.CheckDestination(t.Context(), input, host, nil))
}

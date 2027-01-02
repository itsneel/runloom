package outboundhttp

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
)

func TestPreviewNeverDials(t *testing.T) {
	const host = "payments.example.test"
	input := model.HTTPActivityInput{
		TeamID: "shop", BaseVariable: "PAYMENTS",
		Request: model.HTTPRequest{URL: "https://payments.example.test/charge"},
	}
	private := netip.MustParseAddr("10.0.1.9")
	ips := []netip.Addr{private}
	t.Setenv(privatehttp.HostsKey, `["payments.example.test"]`)
	var lookups, dials int
	policy := Policy{
		AuthenticatedHost: host,
		LookupNetIP: func(_ context.Context, _, name string) ([]netip.Addr, error) {
			require.Equal(t, host, name)
			lookups++
			return ips, nil
		},
		dialContext: func(_ context.Context, _, address string) (net.Conn, error) {
			dials++
			require.Equal(t, "8.8.4.4:443", address)
			return nil, errors.New("counted connection")
		},
	}
	ctx := t.Context()
	preview := func(want string, wantErr error) {
		t.Helper()
		target, err := policy.ResolveDestination(ctx, input, host+":443")
		require.ErrorIs(t, err, wantErr)
		require.Equal(t, want, target)
		require.Zero(t, dials)
	}
	preview("10.0.1.9:443", nil)
	policy.AuthenticatedHost = "other.example.test"
	preview("", ErrPrivateDestination)
	policy.AuthenticatedHost = ""
	preview("", ErrPrivateDestination)
	policy.AuthenticatedHost = host
	ips = []netip.Addr{
		private,
		netip.MustParseAddr("8.8.8.8"),
		netip.MustParseAddr("169.254.169.254"),
	}
	preview("", ErrPrivateDestination)
	ips = nil
	preview("", ErrDNSLookup)
	ips = []netip.Addr{private}
	preview("10.0.1.9:443", nil)
	policy.AuthenticatedHost = ""
	_, err := policy.Dial(ctx, input, "tcp", host+":443")
	require.ErrorIs(t, err, ErrPrivateDestination)
	require.Zero(t, dials)
	t.Setenv(privatehttp.HostsKey, "[]")
	ips = []netip.Addr{netip.MustParseAddr("8.8.4.4")}
	_, err = policy.Dial(ctx, input, "tcp", host+":443")
	require.ErrorContains(t, err, "counted connection")
	require.Equal(t, 8, lookups)
	require.Equal(t, 1, dials)
}

func TestPreviewDeveloperHTTP(t *testing.T) {
	input := model.HTTPActivityInput{
		Request: model.HTTPRequest{URL: "http://localhost:9000/charge"},
	}
	policy := Policy{
		LookupNetIP: func(context.Context, string, string) ([]netip.Addr, error) {
			t.Fatal("developer destinations must be pinned")
			return nil, nil
		},
		dialContext: func(context.Context, string, string) (net.Conn, error) {
			t.Fatal("preview dialed")
			return nil, nil
		},
	}
	t.Setenv("RUNLOOM_DEVELOPER_MODE", "false")
	_, err := policy.ResolveDestination(t.Context(), input, "localhost:9000")
	require.ErrorIs(t, err, ErrPrivateDestination)
	t.Setenv("RUNLOOM_DEVELOPER_MODE", "true")
	_, err = policy.ResolveDestination(t.Context(), input, "localhost:9000")
	require.ErrorIs(t, err, ErrPrivateDestination)
	_, err = policy.ResolveDestination(t.Context(), input, "localhost:8080")
	require.ErrorIs(t, err, ErrPrivateDestination)
}

func TestConnectorRequiresHTTPSAndBoundOrigin(t *testing.T) {
	p := Policy{LookupNetIP: func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}}
	for _, endpoint := range []string{
		"https://other.test",
		"https://api.test:8443",
		"https://user@api.test",
		"ftp://api.test",
	} {
		in := model.HTTPActivityInput{Request: model.HTTPRequest{URL: endpoint}}
		_, err := p.ResolveDestination(t.Context(), in, "api.test:443")
		require.Error(t, err, endpoint)
	}
}

func TestInternationalHostMatchesPreviewAndTransport(t *testing.T) {
	const ascii = "xn--bcher-kva.example"
	p := Policy{LookupNetIP: func(_ context.Context, _, host string) ([]netip.Addr, error) {
		require.Equal(t, ascii, host)
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}}
	input := model.HTTPActivityInput{Request: model.HTTPRequest{URL: "https://bücher.example"}}
	for _, address := range []string{ascii + ":443", "bücher.example:443"} {
		got, err := p.ResolveDestination(t.Context(), input, address)
		require.NoError(t, err)
		require.Equal(t, "8.8.8.8:443", got)
	}
}

package outboundhttp

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestPreviewNeverDials(t *testing.T) {
	const host = "payments.example.test"
	input := model.HTTPActivityInput{
		TeamID: "shop", BaseVariable: "PAYMENTS",
		Request: model.HTTPRequest{URL: "https://payments.example.test/charge"},
	}
	private := netip.MustParseAddr("10.0.1.9")
	ips := []netip.Addr{private}
	grant := host
	var lookups, dials int
	policy := Policy{
		PrivateVariableHost: func(_ context.Context, team, name string) (string, error) {
			require.Equal(t, "shop", team)
			require.Equal(t, "PAYMENTS", name)
			return grant, nil
		},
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
	grant = "other.example.test"
	preview("", ErrPrivateDestination)
	grant = ""
	preview("", ErrPrivateDestination)
	grant = host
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
	grant = ""
	_, err := policy.Dial(ctx, input, "tcp", host+":443")
	require.ErrorIs(t, err, ErrPrivateDestination)
	require.Zero(t, dials)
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
	target, err := policy.ResolveDestination(t.Context(), input, "localhost:9000")
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:9000", target)
	_, err = policy.ResolveDestination(t.Context(), input, "localhost:8080")
	require.ErrorIs(t, err, ErrPrivateDestination)
}

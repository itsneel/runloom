package privatehttp

import (
	"github.com/stretchr/testify/require"
	"net/netip"
	"testing"
)

func TestExactHostAndPrivateNetworks(t *testing.T) {
	require.Equal(t, "orders.example.test", Host("https://ORDERS.example.test:443/orders?a=1"))
	for _, v := range []any{1, "http://orders.example.test", "https://orders.example.test:8443", "https://user@orders.example.test", "https://orders.example.test/#x", "https://10.0.0.1", "https://orders.example.test:/x"} {
		require.Empty(t, Host(v))
	}
	const valid = `[{"team":"test","host":"orders.example.test","cidrs":["10.20.0.0/24","fd00::/8"]}]`
	g, err := Parse(valid)
	require.NoError(t, err)
	networks := g.Networks("test", "orders.example.test")
	require.True(t, PermittedIP(netip.MustParseAddr("10.20.0.10"), networks))
	require.False(t, PermittedIP(netip.MustParseAddr("10.20.1.10"), networks))
	require.False(t, PermittedIP(netip.MustParseAddr("fd00:ec2::254"), networks))
	require.Empty(t, g.Networks("other", "orders.example.test"))
	for _, v := range []string{"0.0.0.0/0", "169.254.0.0/16", "127.0.0.0/8", "10.0.0.0/7", "::/0", "invalid"} {
		_, err := Parse(`[{"team":"test","host":"orders.example.test","cidrs":["` + v + `"]}]`)
		require.Error(t, err)
	}
}

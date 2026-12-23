package privatehttp

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPrivateHTTPSHost(t *testing.T) {
	require.Equal(t, "orders.example.test", Host("https://ORDERS.example.test:443/orders?a=1"))
	for _, v := range []any{
		1,
		"http://orders.example.test",
		"https://orders.example.test:8443",
		"https://user@orders.example.test",
		"https://orders.example.test/#x",
		"https://10.0.0.1",
		"https://orders.example.test:/x",
	} {
		require.Empty(t, Host(v))
	}
}

func TestPermittedPrivateIP(t *testing.T) {
	for _, raw := range []string{
		"10.20.1.10",
		"172.31.0.1",
		"192.168.1.2",
		"fd12::1",
		"::ffff:10.20.0.10",
	} {
		require.True(t, PermittedIP(netip.MustParseAddr(raw)), raw)
	}
	for _, raw := range []string{
		"127.0.0.1",
		"::1",
		"169.254.169.254",
		"fe80::1",
		"fd00:ec2::254",
		"8.8.8.8",
		"fd12::1%en0",
	} {
		require.False(t, PermittedIP(netip.MustParseAddr(raw)), raw)
	}
}

func TestPrivateOriginIgnoresPathAndRejectsInvalidCredentials(t *testing.T) {
	t.Setenv(HostsKey, `["orders.example.test"]`)
	for _, url := range []string{
		"https://orders.example.test/invoice items",
		"https://orders.example.test:443/orders#",
		"https://ORDERS.example.test./orders",
	} {
		require.True(t, Protected(url), url)
	}
	for _, token := range []string{"", " ", "token ", "\ttoken", "token\r\nextra"} {
		require.False(t, ValidToken(token))
	}
	require.True(t, ValidToken("example-token"))
}

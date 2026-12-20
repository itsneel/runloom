package privatehttp

import (
	"encoding/json"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/itsneel/runloom/workflows/internal/config"
)

// DeveloperHTTP pins a literal local destination before dialing. It never
// resolves arbitrary DNS names and does not use an environment proxy.
func DeveloperHTTP(u *url.URL) (string, bool) {
	if u == nil || u.Scheme != "http" || u.User != nil || u.Fragment != "" || u.Opaque != "" ||
		config.Value("RUNLOOM_DEVELOPER_MODE") != "true" {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 || strconv.FormatUint(port, 10) != u.Port() ||
		!strings.EqualFold(u.Host, net.JoinHostPort(host, u.Port())) {
		return "", false
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || ip.Zone() != "" || ip.Is4In6() {
		return "", false
	}
	addr := netip.AddrPortFrom(ip, uint16(port))
	if ip.IsLoopback() {
		return addr.String(), true
	}
	if !PermittedIP(ip) {
		return "", false
	}
	var approved []string
	if json.Unmarshal([]byte(config.Value("RUNLOOM_DEVELOPER_HTTP_ADDRESSES")), &approved) != nil {
		return "", false
	}
	for _, candidate := range approved {
		if allowed, err := netip.ParseAddrPort(candidate); err == nil && allowed == addr {
			return addr.String(), true
		}
	}
	return "", false
}

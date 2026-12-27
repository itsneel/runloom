package outboundhttp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
)

type Policy struct {
	// Set only by the sender after resolving the destination credential.
	AuthenticatedHost string
}

// Explicitly reject special-use networks as well as RFC1918 and loopback.
func PublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, block := range []string{
		"0.0.0.0/8",
		"100.64.0.0/10",
		"192.0.0.0/24",
		"192.0.2.0/24",
		"192.88.99.0/24",
		"198.18.0.0/15",
		"198.51.100.0/24",
		"203.0.113.0/24",
		"240.0.0.0/4",
		"2001::/23",
		"2001:db8::/32",
		"2002::/16",
		"64:ff9b::/96",
		"64:ff9b:1::/48",
	} {
		if netip.MustParsePrefix(block).Contains(ip) {
			return false
		}
	}
	return true
}

var (
	// ErrRunloomDestination indicates a request to a reserved installation endpoint.
	ErrRunloomDestination = errors.New("outbound requests to Runloom are blocked")
	ErrDNSLookup          = errors.New("API DNS lookup failed")
	ErrPrivateDestination = errors.New("API destination is not a public address")
)

func (a Policy) Dial(
	ctx context.Context,
	input model.HTTPActivityInput,
	network, address string,
) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("invalid API address")
	}
	if u, err := url.Parse(input.Request.URL); err == nil && u.Scheme == "http" {
		// A plaintext developer address cannot carry a private API credential.
		return nil, ErrPrivateDestination
	}
	if config.IsSelfHTTPHost(host, nil) {
		return nil, ErrRunloomDestination
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, ErrDNSLookup
	}
	if err := a.CheckDestination(ctx, input, host, ips); err != nil {
		return nil, err
	}
	// Dial the validated address directly: no second DNS lookup / rebinding window.
	return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(
		ctx,
		network,
		net.JoinHostPort(ips[0].String(), port),
	)
}

// CheckDestination verifies every DNS answer before dialing. A public-only
// installation never honors a previously saved private-access flag.
func (a Policy) CheckDestination(
	_ context.Context, input model.HTTPActivityInput, host string, ips []netip.Addr,
) error {
	if config.IsSelfHTTPHost(host, ips) {
		return ErrRunloomDestination
	}
	if len(ips) == 0 {
		return ErrPrivateDestination
	}
	protected := privatehttp.Protected(input.Request.URL)
	if protected && (a.AuthenticatedHost != privatehttp.Host(input.Request.URL) ||
		!strings.EqualFold(strings.TrimSuffix(host, "."), a.AuthenticatedHost)) {
		return ErrPrivateDestination
	}
	for _, ip := range ips {
		if !PublicIP(ip) && (!protected || !privatehttp.PermittedIP(ip)) {
			return ErrPrivateDestination
		}
	}
	return nil
}

func (a Policy) Client(input model.HTTPActivityInput) *http.Client {
	// Only External API steps supply a timeout. Keep webhook, integration and
	// legacy activity defaults independent of the workflow setting.
	headers, total := 30*time.Second, 300*time.Second
	if input.TimeoutSeconds >= 1 && input.TimeoutSeconds <= model.MaxHTTPTimeoutSeconds {
		total = time.Duration(input.TimeoutSeconds) * time.Second
		headers = total
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return a.Dial(ctx, input, network, address)
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: headers,
		DisableCompression:    true,
	}

	return &http.Client{
		Transport: transport,
		Timeout:   total,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

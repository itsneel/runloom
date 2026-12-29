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

	"golang.org/x/net/idna"

	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
)

type Policy struct {
	// For a local operator-configured model server only.
	LocalModel bool
	// Set only after checking the credential for this destination.
	AuthenticatedHost string
	LookupNetIP       func(context.Context, string, string) ([]netip.Addr, error)
	dialContext       func(context.Context, string, string) (net.Conn, error)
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
	target, err := a.ResolveDestination(ctx, input, address)
	if err != nil {
		return nil, err
	}
	dial := a.dialContext
	if dial == nil {
		dial = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	}
	// Dial the validated address directly, without another DNS lookup.
	return dial(ctx, network, target)
}

// ResolveDestination applies the same address policy for preview and dispatch.
// Its return value is for immediate dialing only. Never cache or expose it.
func (a Policy) ResolveDestination(
	ctx context.Context,
	input model.HTTPActivityInput,
	address string,
) (string, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", fmt.Errorf("invalid API address")
	}
	host, err = idna.ToASCII(host)
	if err != nil || host == "" {
		return "", ErrPrivateDestination
	}
	if config.IsSelfHTTPHost(host, nil) {
		return "", ErrRunloomDestination
	}
	u, err := url.Parse(input.Request.URL)
	if err != nil || u.User != nil || u.Fragment != "" {
		return "", ErrPrivateDestination
	}
	expected, err := idna.ToASCII(u.Hostname())
	if err != nil || !strings.EqualFold(expected, host) {
		return "", ErrPrivateDestination
	}
	if a.LocalModel && u.Port() == port {
		if pinned, ok := privatehttp.DeveloperHTTP(u); ok {
			ip := netip.MustParseAddrPort(pinned).Addr()
			if ip.IsLoopback() && !config.IsSelfHTTPHost(host, []netip.Addr{ip}) {
				return pinned, nil
			}
		}
	}
	expectedPort := u.Port()
	if expectedPort == "" {
		expectedPort = "443"
	}
	if u.Scheme != "https" || expectedPort != port {
		return "", ErrPrivateDestination
	}
	lookup := a.LookupNetIP
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	ips, err := lookup(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return "", ErrDNSLookup
	}
	if err := a.CheckDestination(ctx, input, host, ips); err != nil {
		return "", err
	}
	return net.JoinHostPort(ips[0].String(), port), nil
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
		if !privatehttp.PublicIP(ip) && (!protected || !privatehttp.PermittedIP(ip)) {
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

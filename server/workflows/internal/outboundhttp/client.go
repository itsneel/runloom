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

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
)

type Policy struct {
	LookupNetIP func(context.Context, string, string) ([]netip.Addr, error)
	dialContext func(context.Context, string, string) (net.Conn, error)
	// Only set from the current admin-approved webhook record, never from run input.
	ApprovedWebhookHost string
	PrivateVariableHost func(context.Context, string, string) (string, error)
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
	if u, err := url.Parse(input.Request.URL); err == nil && u.Scheme == "http" {
		pinned, ok := privatehttp.DeveloperHTTP(u)
		if !ok || !strings.EqualFold(address, u.Host) {
			return "", ErrPrivateDestination
		}
		return pinned, nil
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

// Authorize the resolved addresses before dialing any of them. A URL-variable
// grant is checked at use time so revoking it also affects waiting runs.
func (a Policy) CheckDestination(
	ctx context.Context,
	input model.HTTPActivityInput,
	host string,
	ips []netip.Addr,
) error {
	private := false
	for _, ip := range ips {
		if !PublicIP(ip) {
			private = true
			break
		}
	}
	if !private {
		return nil
	}
	origin := privatehttp.Host(input.Request.URL)
	if origin == "" || !strings.EqualFold(origin, host) {
		return ErrPrivateDestination
	}
	for _, ip := range ips {
		if !PublicIP(ip) && !privatehttp.PermittedIP(ip) {
			return ErrPrivateDestination
		}
	}
	if a.ApprovedWebhookHost == origin {
		return nil
	}
	if input.BaseVariable == "" || a.PrivateVariableHost == nil {
		return ErrPrivateDestination
	}
	approved, err := a.PrivateVariableHost(ctx, input.TeamID, input.BaseVariable)
	if err != nil {
		return err
	}
	if approved != origin {
		return ErrPrivateDestination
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

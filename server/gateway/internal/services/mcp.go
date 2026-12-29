package services

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

type studioListenerKey struct{}

func mcpPath(p string) bool {
	return p == "/api/v1/mcp" || strings.HasPrefix(p, "/api/v1/mcp/") ||
		p == "/api/v1/studio/mcp" || strings.HasPrefix(p, "/api/v1/studio/mcp/")
}

// Only the private listener can mark a request. HTTP headers never select the listener.
func privateStudio(next http.Handler, host, proxies string) (http.Handler, error) {
	// Local Compose publishes Studio on loopback only. Docker bridges the
	// connection without an upstream ingress or a forwarded address chain.
	local := host == "localhost" && proxies == "local-compose"
	if local {
		proxies = ""
	}
	var trusted []netip.Prefix
	for _, value := range strings.Fields(proxies) {
		block, err := netip.ParsePrefix(value)
		if err != nil || !privateRange(block) {
			return nil, fmt.Errorf("MCP requires private Studio proxy CIDRs")
		}
		trusted = append(trusted, block)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || (!peer.Addr().Unmap().IsPrivate() && !peer.Addr().Unmap().IsLoopback()) ||
			!mcpPath(r.URL.Path) || !studioClient(r, trusted, host, local) {
			http.NotFound(w, r)
			return
		}
		ctx := context.WithValue(r.Context(), studioListenerKey{}, true)
		next.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}

// Studio overwrites X-Real-IP with its immediate peer. Walk backwards only
// through configured ingress hops. Missing source information fails closed.
func studioClient(r *http.Request, trusted []netip.Prefix, host string, local bool) bool {
	peer, err := netip.ParseAddr(r.Header.Get("X-Real-IP"))
	if err != nil {
		return false
	}
	// Match the incoming Studio hostname. A loopback port forward can use
	// localhost and a different port even on a hosted installation.
	direct := peer.Unmap().IsLoopback() || (local && peer.Unmap().IsPrivate())
	incoming := hostname(r.Host)
	alias := incoming == "localhost" || incoming == "127.0.0.1" || incoming == "::1"
	studioHost := strings.EqualFold(incoming, hostname(host))
	if direct {
		return studioHost || alias
	}
	if !studioHost {
		return false
	}
	chain := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	for i := len(chain) - 1; i >= 0; i-- {
		if !trustedProxy(peer, trusted) {
			return false
		}
		peer, err = netip.ParseAddr(strings.TrimSpace(chain[i]))
		if err != nil {
			return false
		}
		if !trustedProxy(peer, trusted) {
			return peer.Unmap().IsPrivate()
		}
	}
	return false
}

func hostname(value string) string {
	if h, _, err := net.SplitHostPort(value); err == nil {
		return h
	}
	return value
}

func privateRange(block netip.Prefix) bool {
	for _, network := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"} {
		allowed := netip.MustParsePrefix(network)
		if block.Bits() >= allowed.Bits() && allowed.Contains(block.Addr()) {
			return true
		}
	}
	return false
}

func trustedProxy(addr netip.Addr, trusted []netip.Prefix) bool {
	for _, block := range trusted {
		if block.Contains(addr.Unmap()) {
			return true
		}
	}
	return false
}

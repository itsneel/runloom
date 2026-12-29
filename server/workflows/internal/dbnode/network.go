package dbnode

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
)

// Private destinations require an operator-approved exact host:port. The same
// dial policy applies to discovery, tests and Mongo replica-set members.
type Network struct {
	Allowed []string
	Blocked []string
}

func (n Network) explicit(address string) bool {
	for _, blocked := range n.Blocked {
		if strings.EqualFold(address, strings.TrimSpace(blocked)) {
			return false
		}
	}
	for _, allowed := range n.Allowed {
		if strings.EqualFold(address, strings.TrimSpace(allowed)) {
			return true
		}
	}
	return false
}

func (n Network) Check(host string, port int, tls bool) error {
	if config.IsSelfHTTPHost(host, nil) {
		return fmt.Errorf("reserved Runloom destination")
	}
	address := net.JoinHostPort(host, fmt.Sprint(port))
	for _, blocked := range n.Blocked {
		if strings.EqualFold(address, strings.TrimSpace(blocked)) {
			return fmt.Errorf("Runloom infrastructure databases cannot be used as connections")
		}
	}
	if !tls && !n.explicit(address) {
		return fmt.Errorf("TLS is required unless an operator explicitly allows this host and port")
	}
	return nil
}

func (n Network) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return nil, fmt.Errorf("only TCP databases are supported")
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("invalid database address")
	}
	for _, blocked := range n.Blocked {
		if strings.EqualFold(address, strings.TrimSpace(blocked)) {
			return nil, &connectionPolicyError{
				"Database destination is blocked. Runloom infrastructure databases cannot " +
					"be used as workflow connections.",
			}
		}
	}
	if config.IsSelfHTTPHost(host, nil) {
		return nil, &connectionPolicyError{"Runloom destinations cannot be used as connections."}
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, &connectionPolicyError{
			"Database hostname cannot be resolved. Check Host and DNS access from the " +
				"Runloom API and worker.",
		}
	}
	if config.IsSelfHTTPHost(host, ips) {
		return nil, &connectionPolicyError{"Runloom destinations cannot be used as connections."}
	}
	// A second DNS alias must not bypass the application-storage exclusion.
	for _, blocked := range n.Blocked {
		blockedHost, blockedPort, splitErr := net.SplitHostPort(blocked)
		if splitErr != nil || blockedPort != port {
			continue
		}
		blockedIPs, resolveErr := net.DefaultResolver.LookupNetIP(ctx, "ip", blockedHost)
		if resolveErr != nil {
			return nil, &connectionPolicyError{
				"Infrastructure destination policy could not be verified. Ask an operator " +
					"to check cluster DNS; the connection was blocked for safety.",
			}
		}
		for _, destination := range ips {
			for _, infrastructure := range blockedIPs {
				if destination.Unmap() == infrastructure.Unmap() {
					return nil, &connectionPolicyError{
						"Database destination is blocked. Runloom infrastructure databases " +
							"cannot be used as workflow connections.",
					}
				}
			}
		}
	}
	approved := n.explicit(address)
	for _, ip := range ips {
		if privatehttp.PublicIP(ip) {
			continue
		}
		// Keep explicitly approved literal loopback database fixtures local.
		literal, err := netip.ParseAddr(host)
		local := err == nil && literal.IsLoopback() && literal == ip.Unmap()
		if !local && !privatehttp.PermittedIP(ip) {
			return nil, &connectionPolicyError{"Database destination is reserved."}
		}
		if !approved {
			return nil, &connectionPolicyError{
				"Private database destination requires operator approval. Ask an operator " +
					"to allow this exact host and port for the API and worker.",
			}
		}
	}
	// Dial the validated address, not a second DNS lookup.
	return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(
		ctx,
		"tcp",
		net.JoinHostPort(ips[0].String(), port),
	)
}

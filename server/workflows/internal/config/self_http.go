package config

import (
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

var selfDNSName = regexp.MustCompile(
	`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?([.][a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`,
)

// IsSelfHTTPHost reserves installation endpoints independently of private HTTP grants.
func IsSelfHTTPHost(host string, addresses []netip.Addr) bool {
	var reserved map[string]bool
	if snapshot := mounted.Load(); snapshot != nil {
		reserved = snapshot.selfHosts
	} else {
		var err error
		reserved, err = selfHTTPHosts(Value)
		if err != nil {
			return true
		}
	}
	if reserved[canonicalHost(host)] {
		return true
	}
	for _, addr := range addresses {
		if reserved[addr.Unmap().String()] {
			return true
		}
	}
	return false
}

func canonicalHost(host string) string {
	host = strings.TrimRight(host, ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().String()
	}
	return strings.ToLower(host)
}

func selfHTTPHosts(value func(string) string) (map[string]bool, error) {
	var hosts []string
	invalid := errors.New("RUNLOOM_SELF_HTTP_HOSTS must be a JSON array of hostnames or IPs")
	if raw := value("RUNLOOM_SELF_HTTP_HOSTS"); raw != "" {
		if json.Unmarshal([]byte(raw), &hosts) != nil || hosts == nil {
			return nil, invalid
		}
	}
	reserved := make(map[string]bool, len(hosts))
	for _, host := range hosts {
		name := canonicalHost(host)
		if ip, err := netip.ParseAddr(name); err != nil || ip.Zone() != "" {
			if len(name) > 253 || !selfDNSName.MatchString(name) {
				return nil, invalid
			}
		}
		reserved[name] = true
	}
	for _, key := range []string{
		"RUNLOOM_AUTH_URL", "RUNLOOM_WORKFLOWS_URL", "RUNLOOM_MANAGEMENT_URL",
	} {
		if u, err := url.Parse(value(key)); err == nil && u.Hostname() != "" {
			reserved[canonicalHost(u.Hostname())] = true
		}
	}
	return reserved, nil
}

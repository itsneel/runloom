// Package privatehttp defines operator-granted HTTPS destinations for URL variables.
package privatehttp

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

var dnsName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Host accepts a literal HTTPS URL with a DNS hostname and the default TLS port.
func Host(value any) string {
	raw, ok := value.(string)
	if !ok || strings.ContainsAny(raw, "\\#\r\n\t ") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if !strings.EqualFold(u.Host, host) && !strings.EqualFold(u.Host, host+":443") {
		return ""
	}
	if len(host) > 253 || !dnsName.MatchString(host) {
		return ""
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return ""
	}
	return host
}

type Grant struct {
	Team  string         `json:"team"`
	Host  string         `json:"host"`
	CIDRs []netip.Prefix `json:"cidrs"`
}
type Grants []Grant

var privateNetworks = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("fc00::/7"),
}
var awsInfrastructure = netip.MustParsePrefix("fd00:ec2::/32")

func Parse(raw string) (Grants, error) {
	if raw == "" {
		return nil, nil
	}
	var grants Grants
	if err := json.Unmarshal([]byte(raw), &grants); err != nil {
		return nil, fmt.Errorf("invalid private HTTP destination grants")
	}
	for i, g := range grants {
		if g.Team == "" || strings.Contains(g.Team, "*") || Host("https://"+g.Host) != g.Host || g.Host == "" || len(g.CIDRs) == 0 {
			return nil, fmt.Errorf("private HTTP grant %d requires a team, a lowercase DNS hostname and private network ranges", i+1)
		}
		for _, prefix := range g.CIDRs {
			private := false
			for _, network := range privateNetworks {
				if prefix.IsValid() && prefix == prefix.Masked() && network.Contains(prefix.Addr()) && network.Bits() <= prefix.Bits() {
					private = true
					break
				}
			}
			if !private {
				return nil, fmt.Errorf("private HTTP grant %d contains an invalid private network range", i+1)
			}
		}
	}
	return grants, nil
}

func (gs Grants) Networks(team, host string) []netip.Prefix {
	var networks []netip.Prefix
	for _, g := range gs {
		if g.Team == team && g.Host == host {
			networks = append(networks, g.CIDRs...)
		}
	}
	return networks
}

func PermittedIP(ip netip.Addr, networks []netip.Prefix) bool {
	ip = ip.Unmap()
	if !ip.IsPrivate() || ip.Zone() != "" || awsInfrastructure.Contains(ip) {
		return false
	}
	for _, n := range networks {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

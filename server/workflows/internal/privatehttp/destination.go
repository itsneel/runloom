// Package privatehttp defines eligible private HTTPS destinations for URL variables.
package privatehttp

import (
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

var dnsName = regexp.MustCompile(
	`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`,
)

// Host accepts a literal HTTPS URL with a DNS hostname and the default TLS port.
func Host(value any) string {
	raw, ok := value.(string)
	if !ok || strings.ContainsAny(raw, "\r\n\t") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if !strings.EqualFold(u.Host, host) && !strings.EqualFold(u.Host, host+":443") {
		return ""
	}
	host = strings.TrimSuffix(host, ".")
	if len(host) > 253 || !dnsName.MatchString(host) {
		return ""
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return ""
	}
	return host
}

// The cloud infrastructure range is unique-local but is reserved for host services.
var awsInfrastructure = netip.MustParsePrefix("fd00:ec2::/32")

// PermittedIP admits only ordinary private IPv4 and unique-local IPv6 addresses.
func PermittedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsPrivate() && ip.Zone() == "" && !awsInfrastructure.Contains(ip)
}

// PublicIP excludes special-use networks as well as RFC1918 and loopback.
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

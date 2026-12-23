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

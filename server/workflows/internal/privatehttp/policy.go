package privatehttp

import (
	"encoding/json"
	"strings"

	"github.com/itsneel/runloom/workflows/internal/config"
)

// HostsKey holds the operator-configured JSON array of approved names.
const HostsKey = "RUNLOOM_PRIVATE_HTTP_HOSTS"

// Credential stores only a team secret reference, never its contents.
type Credential struct {
	Method string `json:"method"`
	Secret string `json:"secret"`
}

// Protected reserves an exact HTTPS origin even if split DNS currently returns
// a public address. Neither a stored team flag nor a DNS answer can grant access.
func Protected(value any) bool {
	host := Host(value)
	if host == "" {
		return false
	}
	var hosts []string
	if json.Unmarshal([]byte(config.Value(HostsKey)), &hosts) != nil {
		return false
	}
	for _, entry := range hosts {
		if strings.EqualFold(entry, host) {
			return true
		}
	}
	return false
}

// Valid checks the authentication method and presence of a secret reference.
func (c Credential) Valid() bool {
	return (c.Method == "bearer" || c.Method == "api_key") && strings.TrimSpace(c.Secret) != ""
}

// ValidToken rejects values a transport might trim. Masking must use the exact wire value.
func ValidToken(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\r\n")
}

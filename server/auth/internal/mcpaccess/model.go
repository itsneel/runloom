// Package mcpaccess owns the persisted authorization contract for MCP connections.
package mcpaccess

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"slices"
	"time"
)

var Permissions = []string{
	"drafts:read",
	"drafts:write",
	"drafts:test",
	"workflows:publish",
	"workflows:read",
	"runs:start",
	"runs:read",
	"runs:cancel",
	"variables:read",
	"variables:create",
	"variables:update",
	"variables:delete",
	"secrets:read",
	"secrets:create",
	"secrets:update",
	"secrets:delete",
	"connections:read",
	"connections:create",
	"connections:update",
	"connections:delete",
	"webhooks:read",
	"webhooks:write",
	"webhooks:test",
	"webhooks:replay",
}

type Connection struct {
	Dedicated   bool      `json:"dedicated,omitempty"`
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	User        string    `json:"user,omitempty"`
	Client      string    `json:"client,omitempty"`
	Team        string    `json:"team"`
	Project     string    `json:"project,omitempty"`
	Permissions []string  `json:"permissions"`
	Expires     time.Time `json:"expires"`
}
type Credential struct {
	Connection string    `json:"connection"`
	Generation string    `json:"generation,omitempty"`
	Scopes     []string  `json:"scopes,omitempty"`
	Expires    time.Time `json:"expires"`
}
type Identity struct {
	Connection
	Org        string   `json:"org"`
	Role       string   `json:"role"`
	Actor      string   `json:"actor"`
	Generation string   `json:"generation,omitempty"`
	Scopes     []string `json:"scopes,omitempty"`
}

func Allowed(role, permission string) bool {
	if !slices.Contains(Permissions, permission) {
		return false
	}
	return role == "admin" ||
		role == "editor" &&
			!slices.Contains(
				[]string{
					"variables:update",
					"variables:delete",
					"secrets:update",
					"secrets:delete",
					"connections:update",
					"connections:delete",
				},
				permission,
			)
}

func NewToken() string {
	var key [32]byte
	rand.Read(key[:])
	return "rlmcp_" + base64.RawURLEncoding.EncodeToString(key[:])
}

func Hash(
	token string,
) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

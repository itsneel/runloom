package dbnode

import (
	"errors"
	"net/url"
	"strings"
)

type OAuthConfig struct {
	Grant        string `json:"grant"`
	ClientID     string `json:"client_id"`
	AuthorizeURL string `json:"authorize_url,omitempty"`
	TokenURL     string `json:"token_url"`
	Origin       string `json:"origin"`
	Scope        string `json:"scope,omitempty"`
	Reconnect    bool   `json:"reconnect,omitempty"`
}

func oauthURL(raw string, origin bool) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= 2048 && u.Hostname() != "" && u.Scheme == "https" &&
		u.User == nil &&
		u.Port() == "" &&
		!strings.ContainsAny(raw, "?#\\") &&
		(!origin || raw == "https://"+strings.ToLower(u.Hostname()))
}

func (c Connection) validateOAuth() error {
	o := c.OAuth
	if o == nil || !oauthURL(o.TokenURL, false) || !oauthURL(o.Origin, true) ||
		strings.TrimSpace(o.ClientID) == "" ||
		len(o.ClientID) > 512 ||
		len(o.Scope) > 1024 ||
		len(c.Password) > 8192 ||
		strings.ContainsAny(o.ClientID+c.Password+o.Scope, "\r\n\x00") ||
		c.Host != "" ||
		c.Database != "" ||
		c.Username != "" ||
		c.Port != 0 ||
		c.SRV ||
		c.RootCAPEM != nil ||
		c.Access != "" ||
		c.AuthSource != "" {
		return errors.New(
			"provide a client ID, HTTPS token URL and lowercase HTTPS API origin without " +
				"path, port or query",
		)
	}
	if o.Grant == "authorization_code" && oauthURL(o.AuthorizeURL, false) ||
		o.Grant == "client_credentials" && o.AuthorizeURL == "" {
		return nil
	}
	return errors.New("choose client credentials or provide an HTTPS authorization endpoint")
}

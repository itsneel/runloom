package api

import (
	"errors"
	"net/url"
	"strings"

	"github.com/itsneel/runloom/workflows/internal/configaccess"
)

func (c mcpCall) configuration() (any, error) {
	resource, action, _ := strings.Cut(c.tool.Permission, ":")
	method := map[string]string{
		"read":   "GET",
		"create": "PUT",
		"update": "PUT",
		"delete": "DELETE",
	}[action]
	path := "/api/v1/studio/environment"
	handler := c.s.Handler()
	if resource != "variables" {
		path = "/api/v1/studio/orgs/" + url.PathEscape(
			c.id.Org,
		) + "/teams/" + url.PathEscape(
			c.id.Team,
		) + "/" + resource
		handler = c.g.management
	}
	if action != "read" {
		name := c.a.Name
		if name == "" || strings.ContainsAny(name, "/.?#%") {
			return nil, errors.New("invalid configuration name")
		}
		path += "/" + url.PathEscape(name)
	}
	var body any
	if method == "PUT" {
		body = map[string]any{"value": c.a.Value}
		if resource == "connections" {
			body = c.a.Value
		}
	}
	r, err := c.request(method, path, body)
	if err != nil {
		return nil, err
	}
	ctx := configaccess.With(
		r.Context(),
		configaccess.Grant{
			Actor:   c.id.Actor,
			Team:    c.id.Team,
			Org:     c.id.Org,
			Action:  action,
			Machine: c.id.Client != "",
		},
	)
	return mcpResponse(r.WithContext(ctx), handler)
}

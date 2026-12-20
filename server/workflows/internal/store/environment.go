package store

import (
	"context"
	"errors"
	"regexp"

	"github.com/itsneel/runloom/workflows/internal/configaccess"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
)

const MaxEnvironmentVariables = 1000

var (
	environmentName    = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]{0,63}$")
	ErrEnvironmentName = errors.New(
		"use a variable name of 1–64 letters, digits or underscores, beginning with " +
			"a letter or underscore",
	)
	ErrEnvironmentExists = errors.New("only a team admin can replace an existing variable")
	ErrEnvironmentLimit  = errors.New("a team can have at most 1000 environment variables")
)

func (s *projectStore) Environment(ctx context.Context) (map[string]any, error) {
	values, _, err := s.EnvironmentSettings(ctx)
	return values, err
}

func (s *projectStore) EnvironmentSettings(
	ctx context.Context,
) (map[string]any, map[string]string, error) {
	catalog, _, err := s.read(ctx, "environment")
	if catalog.Environment == nil {
		catalog.Environment = map[string]any{}
	}
	return catalog.Environment, catalog.PrivateHTTPHosts, err
}

func (s *projectStore) SetEnvironmentVariable(
	ctx context.Context,
	name string,
	value any,
	allowReplace bool,
) error {
	if !environmentName.MatchString(name) {
		return ErrEnvironmentName
	}
	return s.updateScope(ctx, "environment", func(c *ProjectCatalog) error {
		if c.Environment == nil {
			c.Environment = map[string]any{}
		}
		_, exists := c.Environment[name]
		if !configaccess.Matches(ctx, exists) {
			return ErrEnvironmentExists
		}
		if exists && !allowReplace {
			return ErrEnvironmentExists
		}
		if !exists && len(c.Environment) >= MaxEnvironmentVariables {
			return ErrEnvironmentLimit
		}
		if host, approved := c.PrivateHTTPHosts[name]; approved && host != privatehttp.Host(value) {
			delete(c.PrivateHTTPHosts, name)
		}
		c.Environment[name] = value
		return nil
	})
}

func (s *projectStore) DeleteEnvironmentVariable(ctx context.Context, name string) error {
	return s.updateScope(ctx, "environment", func(c *ProjectCatalog) error {
		if _, exists := c.Environment[name]; !exists {
			return ErrNotFound
		}
		delete(c.PrivateHTTPHosts, name)
		delete(c.Environment, name)
		return nil
	})
}

var ErrEnvironmentHostChanged = errors.New("the variable URL has changed; refresh the table")

func (s *projectStore) SetPrivateHTTPHost(
	ctx context.Context,
	name, host string,
	enabled bool,
) error {
	return s.updateScope(ctx, "environment", func(c *ProjectCatalog) error {
		value, ok := c.Environment[name]
		if !ok {
			return ErrNotFound
		}
		if host == "" || privatehttp.Host(value) != host {
			return ErrEnvironmentHostChanged
		}
		if enabled {
			if c.PrivateHTTPHosts == nil {
				c.PrivateHTTPHosts = map[string]string{}
			}
			c.PrivateHTTPHosts[name] = host
		} else {
			delete(c.PrivateHTTPHosts, name)
		}
		return nil
	})
}

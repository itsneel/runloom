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
) (map[string]any, map[string]privatehttp.Credential, error) {
	catalog, _, err := s.read(ctx, "environment")
	if catalog.Environment == nil {
		catalog.Environment = map[string]any{}
	}
	return catalog.Environment, catalog.PrivateHTTPAuth, err
}

func (s *projectStore) SetEnvironmentVariable(
	ctx context.Context,
	name string,
	value any,
	allowReplace bool,
) error {
	return s.setVariable(ctx, name, value, allowReplace, privatehttp.Credential{})
}

func (s *projectStore) SetEnvironmentCredential(
	ctx context.Context, name string, value any, auth privatehttp.Credential,
) error {
	return s.setVariable(ctx, name, value, true, auth)
}

func (s *projectStore) setVariable(
	ctx context.Context, name string, value any, allowReplace bool, auth privatehttp.Credential,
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
		delete(c.PrivateHTTPAuth, name)
		if auth.Valid() {
			if c.PrivateHTTPAuth == nil {
				c.PrivateHTTPAuth = make(map[string]privatehttp.Credential)
			}
			c.PrivateHTTPAuth[name] = auth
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
		delete(c.PrivateHTTPAuth, name)
		delete(c.Environment, name)
		return nil
	})
}

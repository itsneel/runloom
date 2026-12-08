package store

import (
	"context"
	"errors"
	"regexp"

	"github.com/itsneel/runloom/workflows/internal/configaccess"
)

const MaxEnvironmentVariables = 1000

var environmentName = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]{0,63}$")
var ErrEnvironmentName = errors.New("use a variable name of 1–64 letters, digits or underscores, beginning with a letter or underscore")
var ErrEnvironmentExists = errors.New("only a team admin can replace an existing variable")
var ErrEnvironmentLimit = errors.New("a team can have at most 1000 environment variables")

func (s *projectStore) Environment(ctx context.Context) (map[string]any, error) {
	catalog, _, err := s.read(ctx, "environment")
	if catalog.Environment == nil {
		catalog.Environment = map[string]any{}
	}
	return catalog.Environment, err
}

func (s *projectStore) SetEnvironmentVariable(ctx context.Context, name string, value any, allowReplace bool) error {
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
		c.Environment[name] = value
		return nil
	})
}
func (s *projectStore) DeleteEnvironmentVariable(ctx context.Context, name string) error {
	return s.updateScope(ctx, "environment", func(c *ProjectCatalog) error {
		if _, exists := c.Environment[name]; !exists {
			return ErrNotFound
		}
		delete(c.Environment, name)
		return nil
	})
}

package store

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

func Open(ctx context.Context, driver, url, databaseName, dataDir string) (Backend, error) {
	switch strings.ToLower(driver) {
	case "", "file":
		return New(dataDir)
	case "postgres", "postgresql":
		if url == "" {
			return nil, fmt.Errorf("RUNLOOM_DATABASE_URL is required for PostgreSQL")
		}
		return NewPostgres(ctx, url)
	case "mongo", "mongodb":
		if url == "" {
			return nil, fmt.Errorf("RUNLOOM_DATABASE_URL is required for MongoDB")
		}
		return NewMongo(ctx, url, databaseName)
	default:
		return nil, fmt.Errorf("RUNLOOM_DATABASE_DRIVER must be file, postgres, or mongodb")
	}
}

// TeamOpener uses the same application database for both API and internal team views.
func TeamOpener(
	root Backend, driver, url, databaseName, dataDir string,
) func(context.Context, string) (Backend, error) {
	if m, ok := root.(*MongoStore); ok {
		return func(ctx context.Context, team string) (Backend, error) {
			prefix, err := teamPrefix(team)
			if err != nil {
				return nil, err
			}
			return bindMongo(ctx, m.database, prefix+"_")
		}
	}
	return func(ctx context.Context, team string) (Backend, error) {
		return OpenTeam(ctx, driver, url, databaseName, dataDir, team)
	}
}

func teamPrefix(team string) (string, error) {
	id, err := uuid.Parse(team)
	if err != nil || id.String() != team {
		return "", fmt.Errorf("invalid team identifier")
	}
	return "runloom_team_" + strings.ReplaceAll(team, "-", ""), nil
}

func OpenTeam(
	ctx context.Context,
	driver, url, databaseName, dataDir, team string,
) (Backend, error) {
	prefix, err := teamPrefix(team)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(driver) {
	case "postgres", "postgresql":
		return NewPostgresTeam(ctx, url, prefix)
	case "mongo", "mongodb":
		return NewMongoTeam(ctx, url, databaseName, prefix+"_")
	case "", "file":
		return New(filepath.Join(dataDir, "teams", team))
	default:
		return nil, fmt.Errorf("invalid database driver")
	}
}

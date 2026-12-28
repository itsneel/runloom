package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
)

// PurgeTeam removes Management's prompts, budget policies and usage. Use the
// application store directly so retries never initialize missing team stores.
func PurgeTeam(ctx context.Context, root Backend, team string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	prefix, err := teamPrefix(team)
	if err != nil {
		return err
	}
	switch s := root.(type) {
	case *Store:
		dir, err := os.OpenRoot(s.root)
		if err != nil {
			return err
		}
		return errors.Join(dir.RemoveAll(filepath.Join("teams", team)), dir.Close())
	case *PostgresStore:
		schema := pgx.Identifier{prefix}.Sanitize()
		_, err = s.db.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		return err
	case *MongoStore:
		for _, name := range []string{s.projects.Name(), s.usage.Name()} {
			if err := s.database.Collection(prefix + "_" + name).Drop(ctx); err != nil {
				return err
			}
		}
		return nil
	default:
		return errors.New("management storage unavailable")
	}
}

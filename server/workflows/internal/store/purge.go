package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// PurgeTeam acts on the root store, without opening or recreating a team's
// schema, collections or directory on a retry.
func PurgeTeam(ctx context.Context, root Backend, team string) error {
	prefix, err := teamPrefix(team)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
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
		_, err := s.db.ExecContext(
			ctx,
			"DROP SCHEMA IF EXISTS "+pgx.Identifier{prefix}.Sanitize()+" CASCADE",
		)
		return err
	case *MongoStore:
		collections, err := s.database.ListCollectionNames(
			ctx,
			bson.M{"name": bson.M{"$regex": "^" + prefix + "_"}},
		)
		if err != nil {
			return err
		}
		for _, name := range collections {
			if err := s.database.Collection(name).Drop(ctx); err != nil {
				return err
			}
		}
		return nil
	default:
		return errors.New("unsupported root storage")
	}
}

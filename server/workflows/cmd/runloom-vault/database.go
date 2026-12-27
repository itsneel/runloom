package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/itsneel/runloom/workflows/internal/recordset"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

const prefix = "runloom_team_"

var errStorage = errors.New("cannot inspect Workflows database, verify access and name")

type database struct{ driver, url, name string }

func (db database) scan(ctx context.Context, visit visitor) error {
	switch db.driver {
	case "postgres":
		return db.postgres(ctx, visit)
	case "mongodb":
		return db.mongo(ctx, visit)
	default:
		return errors.New("driver must be postgres or mongodb")
	}
}

// Use the storage catalog, including teams no longer visible in Auth. Do not
// run store initialization or schema migrations, even on the first preflight.
func hooks(schema string, repo func(string) recordset.Repository, visit visitor) error {
	id, err := uuid.Parse(strings.TrimPrefix(schema, prefix))
	if err != nil || schema != prefix+strings.ReplaceAll(id.String(), "-", "") {
		return errors.New("unexpected team storage name")
	}
	if err = visit(bucket{repo(store.HookBucket("targets")), id.String(), "targets"}); err != nil {
		return err
	}
	for i := range webhooks.DeliveryBucketCount {
		scope := store.HookBucket(fmt.Sprintf("deliveries/%d", i))
		if err = visit(bucket{repo(scope), id.String(), "deliveries"}); err != nil {
			return err
		}
	}
	return nil
}

func (db database) postgres(ctx context.Context, visit visitor) (result error) {
	cfg, err := pgx.ParseConfig(db.url)
	if err != nil {
		return errStorage
	}
	root := stdlib.OpenDB(*cfg)
	defer func() {
		if root.Close() != nil && result == nil {
			result = errStorage
		}
	}()
	schemas, err := db.schemas(ctx, root)
	if err != nil {
		return err
	}
	if err = visit(bucket{recordset.Postgres(root, "secrets"), "", "secrets"}); err != nil {
		return err
	}
	for _, schema := range schemas {
		scoped := cfg.Copy()
		scoped.RuntimeParams["search_path"] = schema
		conn := stdlib.OpenDB(*scoped)
		err = hooks(
			schema,
			func(s string) recordset.Repository { return recordset.Postgres(conn, s) },
			visit,
		)
		closeErr := conn.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return errStorage
		}
	}
	return nil
}

func (db database) schemas(ctx context.Context, root *sql.DB) (names []string, result error) {
	var name string
	if err := root.QueryRowContext(ctx, "SELECT current_database()").
		Scan(&name); err != nil ||
		name != db.name {
		return nil, errStorage
	}
	rows, err := root.QueryContext(ctx, `SELECT schemaname FROM pg_catalog.pg_tables
 WHERE tablename='runloom_entity_records' AND schemaname ~ '^runloom_team_'
 ORDER BY schemaname`)
	if err != nil {
		return nil, errStorage
	}
	defer func() {
		if rows.Close() != nil && result == nil {
			result = errStorage
		}
	}()
	var out []string
	for rows.Next() {
		var schema string
		if err = rows.Scan(&schema); err != nil {
			return nil, errStorage
		}
		out = append(out, schema)
	}
	if rows.Err() != nil {
		return nil, errStorage
	}
	return out, nil
}

func (db database) mongo(ctx context.Context, visit visitor) (result error) {
	client, err := mongo.Connect(options.Client().ApplyURI(db.url).SetMaxPoolSize(4))
	if err != nil {
		return errStorage
	}
	defer func() {
		if client.Disconnect(ctx) != nil && result == nil {
			result = errStorage
		}
	}()
	d := client.Database(db.name)
	names, err := d.ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return errStorage
	}
	vault := recordset.Mongo(client, d.Collection("runloom_secrets_entities"), "secrets")
	if err = visit(bucket{vault, "", "secrets"}); err != nil {
		return err
	}
	for _, name := range names {
		schema, ok := strings.CutSuffix(name, "_metadata_entities")
		if !ok || !strings.HasPrefix(schema, prefix) {
			continue
		}
		err = hooks(schema, func(s string) recordset.Repository {
			return recordset.Mongo(client, d.Collection(name), s)
		}, visit)
		if err != nil {
			return err
		}
	}
	return nil
}

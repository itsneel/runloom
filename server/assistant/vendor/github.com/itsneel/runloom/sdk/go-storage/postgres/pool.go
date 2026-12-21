// Package postgres opens PostgreSQL pools for Runloom application storage.
// Callers own their pools and initialize their own tables.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

// OpenAccess opens the identity or access repository pool.
func OpenAccess(uri string) (*sql.DB, error) {
	return open(uri, 4)
}

// OpenConsumer opens the consumer ledger pool.
func OpenConsumer(uri string) (*sql.DB, error) {
	return open(uri, 16)
}

// OpenStore opens the application store outside a team schema.
func OpenStore(uri string) (*sql.DB, error) {
	db, err := open(uri, 20)
	if err != nil {
		return nil, err
	}
	db.SetMaxIdleConns(5)
	db.SetConnMaxIdleTime(5 * time.Minute)
	return db, nil
}

// OpenTeam creates a team schema and limits every pooled connection to that search path.
func OpenTeam(ctx context.Context, uri, schema string) (*sql.DB, error) {
	cfg, err := pgx.ParseConfig(uri)
	if err != nil {
		return nil, err
	}
	admin := stdlib.OpenDB(*cfg)
	_, err = admin.ExecContext(
		ctx,
		"CREATE SCHEMA IF NOT EXISTS "+pgx.Identifier{schema}.Sanitize(),
	)
	if err = errors.Join(err, admin.Close()); err != nil {
		return nil, err
	}
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(1)
	db.SetConnMaxIdleTime(5 * time.Minute)
	return db, nil
}

// OpenNative retains pgx's native pool options for the Assistant chat store.
func OpenNative(ctx context.Context, uri string) (*pgxpool.Pool, error) {
	return pgxpool.New(ctx, uri)
}

func open(uri string, limit int) (*sql.DB, error) {
	db, err := sql.Open("pgx", uri)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(limit)
	return db, nil
}

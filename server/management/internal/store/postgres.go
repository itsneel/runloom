package store

import (
	"context"
	"database/sql"

	"github.com/itsneel/runloom/management/internal/recordset"
	"github.com/itsneel/runloom/sdk/go-storage/postgres"
)

const postgresSchema = `
CREATE TABLE IF NOT EXISTS runloom_llm_usage (
 id TEXT PRIMARY KEY, ancestors JSONB NOT NULL, status TEXT NOT NULL, body JSONB NOT NULL
);
CREATE INDEX IF NOT EXISTS runloom_llm_usage_ancestors_idx ON runloom_llm_usage USING GIN ` +
	`(ancestors);
CREATE INDEX IF NOT EXISTS runloom_llm_usage_started_idx ON runloom_llm_usage ` +
	`((body->>'started_at'), id);
`

type PostgresStore struct {
	*promptStore
	*projectStore
	db *sql.DB
}

func NewPostgres(ctx context.Context, url string) (*PostgresStore, error) {
	db, err := postgres.OpenStore(url)
	if err != nil {
		return nil, err
	}
	return initializePostgres(ctx, db)
}

func NewPostgresTeam(ctx context.Context, url, schema string) (*PostgresStore, error) {
	db, err := postgres.OpenTeam(ctx, url, schema)
	if err != nil {
		return nil, err
	}
	return initializePostgres(ctx, db)
}

func initializePostgres(ctx context.Context, db *sql.DB) (*PostgresStore, error) {
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.ExecContext(ctx, postgresSchema+recordset.Schema); err != nil {
		db.Close()
		return nil, err
	}
	s := &PostgresStore{db: db}
	s.projectStore = newProjectStore(s.readProjects, s.swapProjects, nil)
	s.promptStore = &promptStore{repo: recordset.Postgres(s.db, "prompts")}
	return s, nil
}

func (s *PostgresStore) Driver() string { return "postgres" }

func (s *PostgresStore) Health(ctx context.Context) bool { return s.db.PingContext(ctx) == nil }

func (s *PostgresStore) Close(_ context.Context) error { return s.db.Close() }

type rowScanner interface {
	Scan(...any) error
}

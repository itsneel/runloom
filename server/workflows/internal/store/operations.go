package store

import (
	"path/filepath"

	"github.com/itsneel/runloom/workflows/internal/recordset"
)

// The recovery journal is isolated per team and independent of execution records.
// Reuse the same cross-process file locking as the webhook record sets.
func (s *Store) Operations() recordset.Repository {
	return hookFile{s, filepath.Join(s.root, "_operations", "journal.json")}
}

func (s *PostgresStore) Operations() recordset.Repository {
	return recordset.Postgres(s.db, "operations")
}

func (s *MongoStore) Operations() recordset.Repository {
	return recordset.Mongo(s.client, s.projects, "operations")
}

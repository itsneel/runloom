package store

import (
	"path/filepath"

	"github.com/itsneel/runloom/workflows/internal/recordset"
)

// DebugEffects isolates unresolved HTTP effects from execution records.
// Reuse the same cross-process file locking as the webhook record sets.
func (s *Store) DebugEffects() recordset.Repository {
	return hookFile{s, filepath.Join(s.root, "_debug-effects", "journal.json")}
}

// DebugEffects stores team-scoped live request markers.
func (s *PostgresStore) DebugEffects() recordset.Repository {
	return recordset.Postgres(s.db, "debug-effects")
}

// DebugEffects stores team-scoped live request markers.
func (s *MongoStore) DebugEffects() recordset.Repository {
	return recordset.Mongo(s.client, s.projects, "debug-effects")
}

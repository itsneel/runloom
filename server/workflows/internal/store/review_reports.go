package store

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/itsneel/runloom/workflows/internal/recordset"
)

func (s *Store) ReviewReports() recordset.Repository {
	return entityFile{s, "_reports", "review.json"}
}

func (s *PostgresStore) ReviewReports() recordset.Repository {
	return recordset.Postgres(s.db, "review-reports")
}

func (s *MongoStore) ReviewReports() recordset.Repository {
	return recordset.Mongo(s.client, s.projects, "review-reports")
}

// File mode is single-process like the workflow catalog; database adapters use CAS transactions.
type entityFile struct {
	store     *Store
	dir, name string
}
type entityFileDocument struct {
	Revision int64             `json:"revision"`
	Records  recordset.Records `json:"records"`
}

func (p entityFile) read() (entityFileDocument, error) {
	var d entityFileDocument
	err := p.store.readJSON(filepath.Join(p.store.root, p.dir, p.name), &d)
	if errors.Is(err, ErrNotFound) {
		err = nil
	}
	if d.Records == nil {
		d.Records = recordset.Records{}
	}
	return d, err
}

func (p entityFile) Read(ctx context.Context) (recordset.Records, int64, error) {
	p.store.mu.RLock()
	defer p.store.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	d, err := p.read()
	return d.Records, d.Revision, err
}

func (p entityFile) Swap(ctx context.Context, rev int64, r recordset.Records) (bool, error) {
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	d, err := p.read()
	if err != nil || rev != d.Revision {
		return false, err
	}
	err = p.store.writeJSON(
		filepath.Join(p.store.root, p.dir, p.name),
		entityFileDocument{rev + 1, r},
	)
	return err == nil, err
}

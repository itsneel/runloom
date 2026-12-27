package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/itsneel/runloom/workflows/internal/recordset"
)

// Each bucket has a separate revision. Team backends already isolate tenants.
type HookStorage interface {
	HookRecords(string) recordset.Repository
}

// HookBucket resolves the persisted scope used by delivery and offline migration.
func HookBucket(n string) string { return fmt.Sprintf("hooks-%x", sha256.Sum256([]byte(n))) }

func (s *PostgresStore) HookRecords(n string) recordset.Repository {
	return recordset.Postgres(s.db, HookBucket(n))
}

func (s *MongoStore) HookRecords(n string) recordset.Repository {
	return recordset.Mongo(s.client, s.projects, HookBucket(n))
}

type hookFile struct {
	s    *Store
	path string
}

func (s *Store) HookRecords(n string) recordset.Repository {
	return hookFile{s, filepath.Join(s.root, "_webhooks", HookBucket(n)+".json")}
}

func (h hookFile) Read(ctx context.Context) (recordset.Records, int64, error) {
	var d entityFileDocument
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	err := h.s.readJSON(h.path, &d)
	if errors.Is(err, ErrNotFound) {
		err = nil
	}
	if d.Records == nil {
		d.Records = recordset.Records{}
	}
	return d.Records, d.Revision, err
}

func (h hookFile) Swap(ctx context.Context, rev int64, r recordset.Records) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return false, err
	}
	f, err := os.OpenFile(h.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return false, err
	}
	_, v, err := h.Read(ctx)
	if err != nil || v != rev {
		return false, err
	}
	err = h.s.writeJSON(h.path, entityFileDocument{rev + 1, r})
	return err == nil, err
}

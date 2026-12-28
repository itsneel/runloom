package consumer

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Purge removes admission records after Auth revokes the accounts. Payload IDs
// begin with the team UUID and "-consumer-", including orphaned payloads for
// interrupted starts. Remove legacy ledger documents to prevent reimport.
func (r *repository) Purge(ctx context.Context, teams, clients []string) error {
	if err := checkKeys(ctx, teams...); err != nil {
		return err
	}
	if err := checkKeys(ctx, clients...); err != nil {
		return err
	}
	prefixes := make([]string, 0, len(teams))
	for _, id := range teams {
		prefixes = append(prefixes, "payload_"+id+"-consumer-")
	}
	var err error
	switch {
	case r.db != nil:
		err = r.purgePostgres(ctx, prefixes, clients)
	case r.mongo != nil:
		err = r.purgeMongo(ctx, prefixes, clients)
	default:
		return r.purgeFiles(ctx, prefixes, clients)
	}
	if err == nil {
		for _, id := range clients {
			r.migrated.Delete(id)
			r.rateMigrated.Delete(id)
		}
	}
	return err
}

func legacyKeys(clients []string) []string {
	keys := make([]string, 0, 2*len(clients))
	for _, id := range clients {
		keys = append(keys, "ledger_"+id, "ledger_rate-"+id)
	}
	return keys
}

func (r *repository) purgeFiles(ctx context.Context, prefixes, clients []string) error {
	fileMu.Lock()
	defer fileMu.Unlock()
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		for _, prefix := range prefixes {
			if strings.HasPrefix(entry.Name(), prefix) && strings.HasSuffix(entry.Name(), ".json") {
				if err := os.Remove(filepath.Join(r.dir, entry.Name())); err != nil {
					return err
				}
				break
			}
		}
	}
	for _, key := range legacyKeys(clients) {
		if err := os.RemoveAll(filepath.Join(r.dir, key+".json")); err != nil {
			return err
		}
	}
	for _, id := range clients {
		delete(r.fileCache, id)
		if err := os.RemoveAll(filepath.Join(r.dir, "admission", id)); err != nil {
			return err
		}
	}
	return nil
}

func (r *repository) purgePostgres(ctx context.Context, prefixes, clients []string) (err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rollback := tx.Rollback(); rollback != nil && !errors.Is(rollback, sql.ErrTxDone) {
			err = errors.Join(err, rollback)
		}
	}()
	for _, query := range []string{
		`DELETE FROM runloom_consumer_admission_runs WHERE client_id=ANY($1)`,
		`DELETE FROM runloom_consumer_admission_pruned WHERE client_id=ANY($1)`,
		`DELETE FROM runloom_consumer_admission_heads WHERE client_id=ANY($1)`,
		`DELETE FROM runloom_consumer_rate WHERE client_id=ANY($1)`,
	} {
		if _, err := tx.ExecContext(ctx, query, clients); err != nil {
			return err
		}
	}
	scopes := legacyKeys(clients)
	for i := range scopes {
		scopes[i] = "admission/" + scopes[i]
	}
	for i := range prefixes {
		prefixes[i] = "admission/" + prefixes[i]
	}
	for _, query := range []string{
		`DELETE FROM runloom_entity_records WHERE scope=ANY($1) OR scope ^@ ANY($2)`,
		`DELETE FROM runloom_entity_heads WHERE scope=ANY($1) OR scope ^@ ANY($2)`,
	} {
		if _, err := tx.ExecContext(ctx, query, scopes, prefixes); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *repository) purgeMongo(ctx context.Context, prefixes, clients []string) error {
	for _, prefix := range prefixes {
		if _, err := r.collection.DeleteMany(
			ctx,
			bson.M{"_id": bson.M{"$regex": "^" + prefix}},
		); err != nil {
			return err
		}
	}
	if len(clients) == 0 {
		return nil
	}
	ids := bson.M{"$in": clients}
	if _, err := r.collection.DeleteMany(
		ctx,
		bson.M{"scope": bson.M{"$in": legacyKeys(clients)}},
	); err != nil {
		return err
	}
	if _, err := r.runs.DeleteMany(ctx, bson.M{"client_id": ids}); err != nil {
		return err
	}
	for _, id := range clients {
		if _, err := r.pruned.DeleteMany(
			ctx,
			bson.M{"_id": bson.M{"$regex": "^" + id + ":"}},
		); err != nil {
			return err
		}
	}
	for _, collection := range []*mongo.Collection{r.heads, r.rates, r.migrations} {
		if _, err := collection.DeleteMany(ctx, bson.M{"_id": ids}); err != nil {
			return err
		}
	}
	return nil
}

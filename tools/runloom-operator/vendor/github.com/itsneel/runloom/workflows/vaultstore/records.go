// Package vaultstore shares the persisted Workflows vault format with the offline operator.
package vaultstore

import (
	"crypto/sha256"
	"database/sql"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/itsneel/runloom/workflows/internal/recordset"
)

// DeliveryBucketCount is the persisted number of webhook delivery buckets per team.
const DeliveryBucketCount = 32

type (
	// Repository provides revision-checked operations on a single scope.
	Repository = recordset.Repository
	// Records preserves opaque fields while migrating the encrypted values.
	Records = recordset.Records
)

// HookBucket resolves the persisted scope used by delivery and offline migration.
func HookBucket(n string) string { return fmt.Sprintf("hooks-%x", sha256.Sum256([]byte(n))) }

// Postgres opens a scope on an already tenant-scoped database connection.
func Postgres(db *sql.DB, scope string) Repository { return recordset.Postgres(db, scope) }

// Mongo opens a scope in the supplied collection.
func Mongo(client *mongo.Client, collection *mongo.Collection, scope string) Repository {
	return recordset.Mongo(client, collection, scope)
}

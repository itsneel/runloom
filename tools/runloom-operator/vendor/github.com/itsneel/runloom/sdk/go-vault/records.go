// Package vault defines the encrypted record format used by Workflows and the operator.
package vault

import (
	"crypto/sha256"
	"fmt"
)

// DeliveryBucketCount is the persisted number of webhook delivery buckets per team.
const DeliveryBucketCount = 32

// HookBucket resolves the persisted scope used by delivery and offline migration.
func HookBucket(n string) string { return fmt.Sprintf("hooks-%x", sha256.Sum256([]byte(n))) }

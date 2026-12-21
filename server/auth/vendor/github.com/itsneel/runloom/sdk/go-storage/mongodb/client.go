// Package mongodb configures MongoDB clients for Runloom application storage.
package mongodb

import (
	"context"
	"errors"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	// MaxPoolSizeKey limits data connections per server.
	MaxPoolSizeKey = "RUNLOOM_MONGODB_MAX_POOL_SIZE"
	// MaxIdleTimeKey limits how long an unused data connection stays eligible for reuse.
	MaxIdleTimeKey = "RUNLOOM_MONGODB_MAX_IDLE_TIME_SECONDS"
)

// Validate checks the application settings before opening any connections.
func Validate(size, idle string) error {
	_, _, err := limits(size, idle)
	return err
}

// Connect opens one client for the caller to share and disconnect on shutdown.
// Lookup must read the service's configuration snapshot, including any mounted overrides.
func Connect(uri, appName string, lookup func(string) string) (*mongo.Client, error) {
	opts, err := clientOptions(uri, appName, lookup)
	if err != nil {
		return nil, err
	}
	return mongo.Connect(opts)
}

// CloseOnError releases an owned client if service-specific initialization fails.
// Cleanup gets its own deadline even when the initiating request has already timed out.
func CloseOnError(ctx context.Context, client *mongo.Client, cause error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return errors.Join(cause, client.Disconnect(cleanup))
}

func clientOptions(
	uri, appName string,
	lookup func(string) string,
) (*options.ClientOptions, error) {
	size, idle, err := limits(lookup(MaxPoolSizeKey), lookup(MaxIdleTimeKey))
	if err != nil {
		return nil, err
	}
	opts := options.Client().ApplyURI(uri)
	if opts.AppName == nil {
		opts.SetAppName(appName)
	}
	// A positive URI limit may tighten the service policy, never relax it.
	if opts.MaxPoolSize != nil && *opts.MaxPoolSize > 0 {
		size = min(size, *opts.MaxPoolSize)
	}
	if opts.MaxConnIdleTime != nil && *opts.MaxConnIdleTime > 0 {
		idle = min(idle, *opts.MaxConnIdleTime)
	}
	return opts.SetMaxPoolSize(size).SetMaxConnIdleTime(idle), nil
}

func limits(size, idle string) (uint64, time.Duration, error) {
	pool := uint64(5)
	if size != "" {
		n, err := strconv.ParseUint(size, 10, 8)
		if err != nil || len(size) != 1 || n < 1 || n > pool {
			return 0, 0, errors.New(MaxPoolSizeKey + " must be between 1 and 5")
		}
		pool = n
	}
	if idle == "" {
		return pool, time.Minute, nil
	}
	seconds, err := strconv.Atoi(idle)
	if err != nil || seconds < 1 || seconds > 86400 {
		return 0, 0, errors.New(MaxIdleTimeKey + " must be between 1 and 86400")
	}
	return pool, time.Duration(seconds) * time.Second, nil
}

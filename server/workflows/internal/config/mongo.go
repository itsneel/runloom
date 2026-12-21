package config

import (
	"errors"
	"strconv"
	"time"
)

const (
	mongoPoolKey = "RUNLOOM_MONGODB_MAX_POOL_SIZE"
	mongoIdleKey = "RUNLOOM_MONGODB_MAX_IDLE_TIME_SECONDS"
)

// MongoPoolSize bounds the driver pool, preserving a stricter limit in the database URL.
func MongoPoolSize(uriLimit *uint64) uint64 {
	limit := uint64(5)
	if raw := Value(mongoPoolKey); len(raw) == 1 && raw[0] >= '1' && raw[0] <= '5' {
		limit = uint64(raw[0] - '0')
	}
	if uriLimit != nil && *uriLimit > 0 {
		return min(limit, *uriLimit)
	}
	return limit
}

// MongoIdleTime preserves a shorter positive maxIdleTimeMS from the database URL.
func MongoIdleTime(uriLimit *time.Duration) time.Duration {
	limit, err := parseMongoIdleTime(Value(mongoIdleKey))
	if err != nil {
		limit = time.Minute
	}
	if uriLimit != nil && *uriLimit > 0 {
		return min(limit, *uriLimit)
	}
	return limit
}

func validateMongoPool(size, idle string) error {
	if size != "" && (len(size) != 1 || size[0] < '1' || size[0] > '5') {
		return errors.New(mongoPoolKey + " must be between 1 and 5")
	}
	_, err := parseMongoIdleTime(idle)
	return err
}

func parseMongoIdleTime(raw string) (time.Duration, error) {
	if raw == "" {
		return time.Minute, nil
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < 1 || seconds > 86400 {
		return 0, errors.New(mongoIdleKey + " must be between 1 and 86400")
	}
	return time.Duration(seconds) * time.Second, nil
}

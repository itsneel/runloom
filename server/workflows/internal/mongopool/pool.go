// Package mongopool configures application storage independently of workflow database nodes.
package mongopool

import (
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/itsneel/runloom/workflows/internal/config"
)

// Options configures the shared application client for Workflows or Worker.
func Options(uri string) *options.ClientOptions {
	opts := options.Client().ApplyURI(uri)
	if opts.AppName == nil {
		name := "runloom-workflows"
		if config.Value("RUNLOOM_WORKER_HEALTH_ADDRESS") != "" {
			name = "runloom-worker"
		}
		opts.SetAppName(name)
	}
	opts.SetMaxConnIdleTime(config.MongoIdleTime(opts.MaxConnIdleTime))
	return opts.SetMaxPoolSize(config.MongoPoolSize(opts.MaxPoolSize))
}

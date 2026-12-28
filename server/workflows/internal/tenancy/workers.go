package tenancy

import (
	"context"
	"log"
	"slices"
	"sync/atomic"
	"time"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/itsneel/runloom/workflows/internal/protection"
)

// Workers hosts independent SDK pollers per org. Process resources are shared;
// this is namespace/task-queue isolation, not process or credential isolation.
type Workers struct {
	Pool        *Pool
	Build       func(client.Client) worker.Worker
	lastSuccess atomic.Int64
}

type workerEntry struct {
	client client.Client
	worker worker.Worker
}
type workerSet map[string]workerEntry

func (f *Workers) Ready() bool {
	last := f.lastSuccess.Load()
	return last > 0 && time.Since(time.Unix(0, last)) < time.Minute
}

// Pool.List returns a sorted, complete view on success. Never stop pollers
// on a failed scan, or stop a worker twice during shutdown.
func (active workerSet) stopMissing(names []string) {
	for name, e := range active {
		if _, ok := slices.BinarySearch(names, name); !ok {
			e.worker.Stop()
			e.client.Close()
			delete(active, name)
		}
	}
}

// Run reconciles namespace pollers until cancellation.
func (f *Workers) Run(ctx context.Context) {
	active := workerSet{}
	defer active.stopMissing(nil)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		check, cancel := context.WithTimeout(ctx, 20*time.Second)
		names, err := f.Pool.List(check)
		if err == nil {
			active.stopMissing(names)
			for _, name := range names {
				if _, ok := active[name]; ok {
					continue
				}
				options, e := protection.TemporalOptions(f.Pool.address, name)
				if e != nil {
					err = e
					break
				}
				c, e := client.NewClientFromExisting(f.Pool.Cluster, options)
				if e != nil {
					err = e
					break
				}
				w := f.Build(c)
				if e = w.Start(); e != nil {
					c.Close()
					err = e
					break
				}
				active[name] = workerEntry{c, w}
				log.Printf("worker polling organization namespace %s", name)
			}
		}
		cancel()
		if err == nil {
			f.lastSuccess.Store(time.Now().UnixNano())
		} else if ctx.Err() == nil {
			log.Print("organization worker reconciliation failed; will retry (details withheld)")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

package codeexec

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/itsneel/runloom/workflows/internal/config"
)

// Retain at most 64 waiting inputs per worker, with space for other teams.
const (
	maxWaiting   = 64
	queueTimeout = 30 * time.Second
)

type waiter struct {
	team     string
	ready    chan struct{}
	admitted bool
}
type runnerQueue struct {
	mu                              sync.Mutex
	globalLimit, teamLimit, running int
	active                          map[string]int
	waiting                         []*waiter
}

func configuredLimit(key string, fallback int) (int, error) {
	value := config.Value(key)
	if value == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > 64 {
		return 0, fmt.Errorf("%s must be between 1 and 64", key)
	}
	return n, nil
}

var capacity = sync.OnceValues(func() (*runnerQueue, error) {
	total, err := configuredLimit("RUNLOOM_CODE_MAX_CONCURRENT", 2)
	if err != nil {
		return nil, err
	}
	team, err := configuredLimit("RUNLOOM_CODE_MAX_PER_TEAM", 1)
	if err != nil {
		return nil, err
	}
	if team > total {
		return nil, fmt.Errorf("per-team code runner limit exceeds worker limit")
	}
	return &runnerQueue{globalLimit: total, teamLimit: team, active: map[string]int{}}, nil
})

// Admit the oldest eligible waiter. A saturated team cannot block another team.
func (q *runnerQueue) dispatch() {
	for i := 0; i < len(q.waiting) && q.running < q.globalLimit; {
		w := q.waiting[i]
		if q.active[w.team] >= q.teamLimit {
			i++
			continue
		}
		q.waiting = slices.Delete(q.waiting, i, i+1)
		q.running++
		q.active[w.team]++
		w.admitted = true
		close(w.ready)
	}
}

func (q *runnerQueue) release(team string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.running--
	q.active[team]--
	if q.active[team] == 0 {
		delete(q.active, team)
	}
	q.dispatch()
}

func (q *runnerQueue) acquire(ctx context.Context, team string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	q.mu.Lock()
	n := 0
	for _, w := range q.waiting {
		if w.team == team {
			n++
		}
	}
	if len(q.waiting) >= maxWaiting || n >= maxWaiting/2 {
		q.mu.Unlock()
		return nil, ErrBusy
	}
	w := &waiter{team: team, ready: make(chan struct{})}
	q.waiting = append(q.waiting, w)
	q.dispatch()
	q.mu.Unlock()
	wait, cancel := context.WithTimeout(ctx, queueTimeout)
	defer cancel()
	select {
	case <-w.ready:
		if err := wait.Err(); err == nil {
			return func() { q.release(team) }, nil
		}
	case <-wait.Done():
	}
	q.mu.Lock()
	if w.admitted {
		q.mu.Unlock()
		q.release(team)
	} else {
		i := slices.Index(q.waiting, w)
		q.waiting = slices.Delete(q.waiting, i, i+1)
		q.mu.Unlock()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, ErrBusy
}

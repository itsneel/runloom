package codeexec

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/codecontract"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestOutputWriterCannotBypassLimit(t *testing.T) {
	var output limitedBuffer
	_, err := io.Copy(&output, bytes.NewReader(make([]byte, codecontract.MaxJSONBytes+8193)))
	require.Error(t, err)
	require.True(t, output.overflow)
	require.LessOrEqual(t, len(output.Bytes()), codecontract.MaxJSONBytes+8192)
}

func TestIsolatedProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runloom-code")
	build := exec.Command("go", "build", "-o", path, "../../cmd/code")
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))
	t.Setenv("RUNLOOM_CODE_RUNNER", path)
	t.Setenv("RUNLOOM_TEST_SECRET", "not-for-code")
	input := model.CodeActivityInput{
		TeamID: "team-a",
		Code: model.JavaScriptCode{
			Runtime: codecontract.Runtime,
			Source:  "return {answer: input.value * 2}",
		},
		Input: map[string]any{"value": 21},
	}
	value, err := Execute(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"answer": float64(42)}, value)
	input.Code.Source = "while (true) {}"
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err = Execute(ctx, input)
	require.ErrorContains(t, err, "canceled")
	input.Code.Source = "return null"
	_, err = Execute(context.Background(), input)
	require.NoError(t, err, "cancellation must release capacity")
	t.Setenv("RUNLOOM_CODE_RUNNER", filepath.Join(t.TempDir(), "missing"))
	_, err = Execute(context.Background(), input)
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestCapacityWaitAndCancellation(t *testing.T) {
	q := &runnerQueue{globalLimit: 2, teamLimit: 1, active: map[string]int{}}
	release, err := q.acquire(t.Context(), "a")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { _, err := q.acquire(ctx, "a"); done <- err }()
	require.Eventually(
		t,
		func() bool { q.mu.Lock(); defer q.mu.Unlock(); return len(q.waiting) == 1 },
		time.Second,
		time.Millisecond,
	)
	other, err := q.acquire(t.Context(), "b")
	require.NoError(t, err)
	other()
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
	next := make(chan func(), 1)
	go func() { r, _ := q.acquire(t.Context(), "a"); next <- r }()
	require.Eventually(
		t,
		func() bool { q.mu.Lock(); defer q.mu.Unlock(); return len(q.waiting) == 1 },
		time.Second,
		time.Millisecond,
	)
	release()
	(<-next)()
	require.Empty(t, q.active)
	require.Empty(t, q.waiting)
}

func TestCapacityDrainsTwentyConcurrentRequests(t *testing.T) {
	q := &runnerQueue{globalLimit: 2, teamLimit: 1, active: map[string]int{}}
	release, err := q.acquire(t.Context(), "team")
	require.NoError(t, err)
	results := make(chan error, 20)
	for range 20 {
		go func() {
			done, err := q.acquire(t.Context(), "team")
			if err == nil {
				done()
			}
			results <- err
		}()
	}
	require.Eventually(
		t,
		func() bool { q.mu.Lock(); defer q.mu.Unlock(); return len(q.waiting) == 20 },
		3*time.Second,
		time.Millisecond,
	)
	release()
	for range 20 {
		require.NoError(t, <-results)
	}
}

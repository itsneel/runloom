package store

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnvironmentTeamLimitAndConcurrentCreate(t *testing.T) {
	ctx := t.Context()
	first, err := New(t.TempDir())
	require.NoError(t, err)
	second, err := New(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, first.updateScope(ctx, "environment", func(c *ProjectCatalog) error {
		c.Environment = map[string]any{}
		for i := 0; i < MaxEnvironmentVariables-1; i++ {
			c.Environment[fmt.Sprintf("KEY_%d", i)] = nil
		}
		return nil
	}))
	results := make(chan error, 2)
	for _, key := range []string{"ONE", "TWO"} {
		go func() { results <- first.SetEnvironmentVariable(ctx, key, "new", true) }()
	}
	a, b := <-results, <-results
	if a == nil {
		require.ErrorIs(t, b, ErrEnvironmentLimit)
	} else {
		require.ErrorIs(t, a, ErrEnvironmentLimit)
		require.NoError(t, b)
	}
	require.NoError(
		t,
		first.SetEnvironmentVariable(ctx, "KEY_0", map[string]any{"enabled": true}, true),
	)
	values, err := first.Environment(ctx)
	require.NoError(t, err)
	require.Len(t, values, 1000)
	require.ErrorIs(
		t,
		first.SetEnvironmentVariable(ctx, "bad.key", "no", false),
		ErrEnvironmentName,
	)
	values, err = second.Environment(ctx)
	require.NoError(t, err)
	require.Empty(t, values)
	require.NoError(t, first.DeleteEnvironmentVariable(ctx, "KEY_0"))
	require.NoError(t, first.SetEnvironmentVariable(ctx, "REPLACEMENT", true, true))
}

func TestConcurrentEditorCreatesCannotReplaceVariable(t *testing.T) {
	projects, err := New(t.TempDir())
	require.NoError(t, err)
	ctx := t.Context()
	results := make(chan error, 2)
	for _, value := range []string{"first", "second"} {
		go func() { results <- projects.SetEnvironmentVariable(ctx, "SHARED", value, false) }()
	}
	require.ElementsMatch(t, []error{nil, ErrEnvironmentExists}, []error{<-results, <-results})
}

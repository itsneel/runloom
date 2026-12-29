package consumer

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExclusiveServiceAccountScopes(t *testing.T) {
	p := Policy{Name: "isolated", AllWorkflows: true, RequestsPerMinute: 30, MaxConcurrentRuns: 1}
	for _, scope := range []string{
		"workflows:read", "runs:start", "runs:read", "runs:cancel",
		"runs:callback", "runs:signal", "mcp:access",
	} {
		p.Scopes = []string{scope}
		require.NoError(t, p.Validate())
		p.Scopes = []string{scope, "mcp:access"}
		require.Error(t, p.Validate(), scope)
	}
}

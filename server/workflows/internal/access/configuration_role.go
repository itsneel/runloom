package access

import (
	"context"

	"github.com/example/runloom/workflows/internal/configaccess"
)

func ConfigurationRole(ctx context.Context, state State, team, actor string) (string, string) {
	g, ok := configaccess.Current(ctx)
	if ok && g.Machine && g.Actor == actor && g.Team == team {
		if _, exists := state.Orgs[g.Org].Teams[team]; exists {
			return g.Org, "admin"
		}
		return "", ""
	}
	return TeamRole(state, team, actor)
}

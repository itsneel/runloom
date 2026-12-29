package access

import (
	"context"

	"github.com/itsneel/runloom/workflows/internal/configaccess"
)

func ConfigurationRole(ctx context.Context, state State, team, actor string) (string, string) {
	g, ok := configaccess.Current(ctx)
	if ok && g.Machine && g.Actor == actor && g.Team == team {
		if g.Org != "" && TeamOrganization(state, team) == g.Org {
			return g.Org, "admin"
		}
		return "", ""
	}
	return TeamRole(state, team, actor)
}

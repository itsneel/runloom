package definition

import (
	"testing"

	"github.com/example/runloom/workflows/internal/model"
	"github.com/stretchr/testify/require"
)

func TestNestedConfigurationReferences(t *testing.T) {
	leaf := model.Step{
		Integration: &model.Integration{Secret: "billing-key"},
		If:          &model.ConditionExpression{Operator: "exists", Left: "${env.SETTINGS.enabled}"},
	}
	then := model.Step{Then: []model.Step{leaf}}
	parallel := model.Step{Branches: []model.Branch{{Steps: []model.Step{then}}}}
	handler := model.SignalHandler{Steps: []model.Step{{Else: []model.Step{parallel}}}}
	d := model.Definition{Description: "${env.UNUSED}", SignalHandlers: []model.SignalHandler{handler}}
	require.True(t, UsesSecret(d, "billing-key"))
	require.False(t, UsesSecret(d, "billing"))
	require.True(t, UsesEnvironmentVariable(d, "SETTINGS"))
	require.False(t, UsesEnvironmentVariable(d, "SET"))
	require.False(t, UsesEnvironmentVariable(d, "UNUSED"))
	d.Output = map[string]any{"all": "${env}"}
	require.True(t, UsesEnvironmentVariable(d, "UNUSED"))
}

package definition

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestExternalOnlySignalConstraints(t *testing.T) {
	d := model.Definition{
		ID:            "orders",
		SchemaVersion: "1.0",
		Name:          "Orders",
		Steps: []model.Step{
			{
				ID:           "payment",
				Type:         "signal",
				SignalName:   "payment.received",
				Prompt:       "Await payment",
				ExternalOnly: true,
			},
		},
	}
	valid, err := NormalizeDraftSnapshot(d)
	require.NoError(t, err)
	require.Nil(t, valid.Steps[0].TimeoutSeconds)
	require.Equal(t, "fail", valid.Steps[0].OnTimeout)
	d.Kind = "child"
	_, err = NormalizeDraftSnapshot(d)
	require.ErrorContains(t, err, "consumer-owned main")
	d.Kind = "main"
	d.Steps[0].OnTimeout = "continue"
	_, err = NormalizeDraftSnapshot(d)
	require.ErrorContains(t, err, "external_only")
	d.Steps[0] = model.Step{ID: "timer", Type: "wait", Seconds: 1, ExternalOnly: true}
	_, err = NormalizeDraftSnapshot(d)
	require.ErrorContains(t, err, "external_only")
}

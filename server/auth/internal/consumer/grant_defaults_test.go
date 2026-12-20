package consumer

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGrantDefaultsPreserveEarlierDisclosure(t *testing.T) {
	old := []Grant{
		{DefinitionID: "hidden"},
		{DefinitionID: "filtered", OutputFields: []string{"receipt"}},
		{DefinitionID: "full", FullRunData: true},
	}
	p := Policy{
		Grants: []Grant{
			{DefinitionID: "new"},
			{DefinitionID: "hidden"},
			{DefinitionID: "filtered"},
			{DefinitionID: "full"},
			{DefinitionID: "explicit", InputFields: []string{}},
		},
	}
	p.ApplyRunDataDefaults(old)
	require.True(t, p.Grants[0].FullRunData)
	require.False(t, p.Grants[1].FullRunData)
	require.False(t, p.Grants[2].FullRunData)
	require.Equal(t, []string{"receipt"}, p.Grants[2].OutputFields)
	require.True(t, p.Grants[3].FullRunData)
	require.False(t, p.Grants[4].FullRunData)
}

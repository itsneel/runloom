package mcp

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

func TestEveryDiscoveredNodeHasAValidExample(t *testing.T) {
	spec, err := os.ReadFile("../api/studio.openapi.json")
	require.NoError(t, err)
	n, err := LoadNodes(spec)
	require.NoError(t, err)
	require.Equal(t, len(n.examples), len(n.list))
	for _, node := range n.list {
		t.Run(node.Type, func(t *testing.T) {
			value, err := n.Tool("get_node_definition", node.Type)
			require.NoError(t, err)
			schema := value.(map[string]any)["schema"]
			var document, example any
			raw, err := json.Marshal(schema)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &document))
			raw, err = json.Marshal(n.examples[node.Type])
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &example))
			compiler := jsonschema.NewCompiler()
			require.NoError(t, compiler.AddResource("urn:runloom:node", document))
			compiled, err := compiler.Compile("urn:runloom:node")
			require.NoError(t, err)
			require.NoError(t, compiled.Validate(example))
		})
	}
}

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type scenario struct {
	Name, Kind, Path, Method, Action string
	Reject                           bool
	Body, Want                       any
	Status                           int
}

func TestMatrix(t *testing.T) {
	file := os.Getenv("E2E_CASES")
	if file == "" {
		t.Fatal("use make e2e-api")
	}
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	var scenarios []scenario
	require.NoError(t, json.Unmarshal(data, &scenarios))
	var mcp client
	for _, tc := range scenarios {
		if tc.Kind == "node" || tc.Kind == "tool" {
			mcp = matrixConnection(t)
			break
		}
	}
	calendar := setup(t, "calendar")
	for _, tc := range scenarios {
		if tc.Kind == "schedule" {
			calendar.save()
			calendar.publish()
			break
		}
	}
	runtime := setup(t, "snapshots")
	for _, tc := range scenarios {
		if tc.Kind == "run" {
			runtime.save()
			break
		}
	}
	for i, tc := range scenarios {
		t.Run(tc.Name, func(t *testing.T) {
			c := setup(t, fmt.Sprintf("case-%d", i))
			switch tc.Kind {
			case "anonymous", "team", "studio", "foreign":
				t.Parallel()
				if tc.Kind == "team" {
					tc.Path = c.prefix + "/" + tc.Path
				}
				if tc.Kind == "anonymous" || tc.Kind == "team" {
					c = c.as("")
				}
				if tc.Kind == "foreign" {
					c.team = uuid.NewString()
				}
				res := c.call(tc.Method, tc.Path, nil)
				if res.StatusCode() != tc.Status {
					t.Fatalf("expected %d got %d", tc.Status, res.StatusCode())
				}
			case "schedule":
				testCalendar(t, c, calendar.id, tc)
			case "run":
				t.Parallel()
				c.id = runtime.id
				runSnapshot(t, c, tc)
			case "variable":
				key := strings.ToUpper(strings.ReplaceAll(c.id, "-", "_"))
				path := studio + "/environment/" + key
				c.ok("PUT", path, tc.Body)
				t.Cleanup(func() { c.ok("DELETE", path, nil) })
				require.Equal(t, tc.Body.(obj)["value"], c.get(studio + "/environment")[key])
			case "code":
				r := c.call("POST", studio+"/code/test", tc.Body)
				if r.StatusCode() != tc.Status {
					t.Fatalf("expected %d got %d", tc.Status, r.StatusCode())
				}
				if tc.Status == 200 {
					var value obj
					require.NoError(t, json.Unmarshal(r.Body(), &value))
					require.Equal(t, tc.Want, value["output"])
				}
			case "node", "tool":
				conn := mcp
				conn.t = t
				tool := tc.Path
				args := obj{}
				if tc.Kind == "node" {
					tool = "get_node_definition"
					args["type"] = tc.Path
				}
				response := conn.json("POST", "/api/v1/mcp", obj{"jsonrpc": "2.0", "id": i + 1, "method": "tools/call", "params": obj{"name": tool, "arguments": args}}, "MCP-Protocol-Version", "2025-11-25", "Accept", "application/json, text/event-stream")
				result, ok := response["result"].(obj)
				require.True(t, ok)
				require.NotEqual(t, true, result["isError"])
				content := result["content"].([]any)
				require.NotEmpty(t, content)
				payload := text(content[0].(obj), "text")
				require.True(t, json.Valid([]byte(payload)))
				if tc.Kind == "node" {
					var contract obj
					require.NoError(t, json.Unmarshal([]byte(payload), &contract))
					require.Equal(t, tc.Path, contract["type"])
					require.Equal(t, tc.Path, contract["example"].(obj)["type"])
					require.NotEmpty(t, contract["schema"].(obj)["$ref"])
					require.Contains(t, contract["expression_roots"], "run")
				}
			case "definition":
				t.Parallel()
				r := c.call("POST", defs+"/validate", tc.Body)
				if r.StatusCode() != tc.Status {
					var v obj
					_ = json.Unmarshal(r.Body(), &v)
					t.Fatalf("expected %d got %d %.105s", tc.Status, r.StatusCode(), text(v, "detail"))
				}
				var response obj
				require.NoError(t, json.Unmarshal(r.Body(), &response))
				if tc.Status == 200 {
					require.Equal(t, true, response["valid"])
					actual := response["definition"].(obj)
					require.Equal(t, tc.Body.(obj)["id"], actual["id"])
					require.Len(t, actual["steps"], len(tc.Body.(obj)["steps"].([]any)))
				} else {
					require.NotEmpty(t, response["detail"])
				}
			default:
				t.Fatalf("missing scenario handler %d", i)
			}
		})
	}
}

func matrixConnection(t *testing.T) client {
	c := setup(t, "contracts")
	path := studio + "/mcp/access/"
	if c.get(path + "status")["enabled"] != true {
		c.ok("PUT", path+"enabled", obj{"enabled": true})
		t.Cleanup(func() { c.ok("PUT", path+"enabled", obj{"enabled": false}) })
	}
	res := c.post(path+"connections", obj{"name": c.id, "project": "default", "permissions": []string{"drafts:read", "connections:read"}, "days": 1})
	id := text(res["connection"].(obj), "id")
	require.NotEmpty(t, id)
	t.Cleanup(func() { c.ok("DELETE", path+"connections/"+id, nil) })
	return c.as("Bearer " + text(res, "token"))
}

// One saved draft owns the runs. Each request gets a separate snapshot and execution ID.
func runSnapshot(t *testing.T, c client, tc scenario) {
	body := tc.Body.(obj)
	body["definition"].(obj)["id"] = c.id
	started := c.post(defs+"/"+c.id+"/test", body)
	id := text(started, "workflow_id")
	require.NotEmpty(t, id)
	path := runs + "/" + id
	finished := false
	t.Cleanup(func() {
		if !finished && c.get(path)["temporal_status"] == "running" {
			c.ok("POST", path+"/cancel", obj{})
		}
	})
	require.Equal(t, true, started["is_test"])
	require.Equal(t, float64(0), started["definition_version"])
	switch tc.Action {
	case "approval":
		c.wait(id, "waiting_approval")
		c.ok("POST", path+"/approvals", obj{"step_id": "task", "approved": !tc.Reject, "comment": "Synthetic decision"})
	case "pause":
		c.wait(id, "paused")
		c.ok("POST", path+"/resume", obj{"step_id": "task", "payload": obj{}})
	case "signal":
		c.wait(id, "waiting_signal")
		c.ok("POST", path+"/signals/invoice.approved", obj{"payload": obj{"value": true}})
	case "callback":
		c.wait(id, "waiting_callback")
		c.ok("POST", studio+"/callbacks/"+id+"/task", obj{"payload": obj{"value": true}})
	}
	c.wait(id, "completed")
	finished = true
	run := c.get(path + "/history")["run"].(obj)
	require.Equal(t, started["run_id"], run["temporal_run_id"])
	require.Equal(t, tc.Want, run["output"])
}

func testCalendar(t *testing.T, c client, definition string, tc scenario) {
	body := obj{"name": c.id, "definition_id": definition, "version": 1, "paused": true}
	for k, v := range tc.Body.(obj) {
		body[k] = v
	}
	path := studio + "/schedules"
	r := c.call("POST", path, body)
	if r.IsSuccess() {
		var created obj
		require.NoError(t, json.Unmarshal(r.Body(), &created))
		id := text(created, "id")
		require.NotEmpty(t, id)
		path += "/" + id
		t.Cleanup(func() { c.ok("DELETE", path, nil) })
		saved := c.get(path)
		require.Equal(t, true, saved["paused"])
		require.Equal(t, definition, saved["definition_id"])
		require.Equal(t, c.id, saved["name"])
		for _, key := range []string{"cron", "time_zone", "interval_seconds"} {
			if v, ok := body[key]; ok {
				require.Equal(t, v, saved[key])
			}
		}
		if body["at"] != nil {
			require.Equal(t, "2090-05-12T14:30:00Z", saved["at"])
		}
	}
	require.Equal(t, tc.Status, r.StatusCode())
}

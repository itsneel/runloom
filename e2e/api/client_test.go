package e2e

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/stretchr/testify/require"
)

type (
	obj    = map[string]any
	client struct {
		t                       *testing.T
		http                    *resty.Client
		team, token, prefix, id string
	}
)

const (
	studio = "/api/v1/studio"
	defs   = studio + "/definitions"
	runs   = studio + "/runs"
)

func setup(t *testing.T, slug string) client {
	t.Helper()
	token, team := os.Getenv("E2E_AUTH"), os.Getenv("E2E_TEAM")
	require.NotEmpty(t, token, "use make e2e-api")
	require.NotEmpty(t, team)
	c := resty.New().
		SetBaseURL("http://localhost:4200").
		SetRedirectPolicy(resty.NoRedirectPolicy()).
		SetTimeout(35 * time.Second)
	c.SetTransport(&http.Transport{Proxy: nil})
	t.Cleanup(c.GetClient().CloseIdleConnections)
	return client{
		t,
		c,
		team,
		token,
		studio + "/orgs/" + os.Getenv("E2E_ORG") + "/teams/" + team,
		os.Getenv("E2E_RUN") + "-" + slug,
	}
}

func (c client) as(token string) client { c.token = token; c.team = ""; return c }
func (c client) call(method, path string, body any, headers ...string) *resty.Response {
	c.t.Helper()
	r := c.http.R().SetHeader("Accept", "application/json")
	if c.token != "" {
		r.SetHeader("Authorization", c.token)
	}
	if c.team != "" {
		r.SetHeader("X-Runloom-Team", c.team)
	}
	if body != nil {
		r.SetBody(body).SetHeader("Content-Type", "application/json")
	}
	for i := 0; i < len(headers); i += 2 {
		r.SetHeader(headers[i], headers[i+1])
	}
	res, err := r.Execute(method, path)
	require.NoError(c.t, err)
	return res
}

func (c client) ok(method, path string, body any, headers ...string) *resty.Response {
	c.t.Helper()
	r := c.call(method, path, body, headers...)
	if !r.IsSuccess() {
		c.t.Fatalf("%s %s HTTP %d", method, path, r.StatusCode())
	}
	return r
}

func (c client) json(method, path string, body any, headers ...string) obj {
	c.t.Helper()
	r := c.ok(method, path, body, headers...)
	var v obj
	require.NoError(c.t, json.Unmarshal(r.Body(), &v))
	return v
}
func (c client) get(path string) obj         { c.t.Helper(); return c.json("GET", path, nil) }
func (c client) post(path string, v any) obj { c.t.Helper(); return c.json("POST", path, v) }
func (c client) record(line string) {
	c.t.Helper()
	file, err := os.OpenFile(os.Getenv("E2E_LEDGER"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	require.NoError(c.t, err)
	_, err = file.WriteString(line + "\n")
	require.NoError(c.t, file.Close())
	require.NoError(c.t, err)
}

// A completion record is written only after the cleanup request succeeds.
// The suite runner replays outstanding entries on teardown or next setup.
func (c client) track(kind, id string) func() {
	c.t.Helper()
	require.NotEmpty(c.t, id)
	require.NotContains(c.t, id, "\n")
	record := kind + " " + c.id + " " + id
	c.record(record)
	return func() { c.record("-" + record) }
}

func (c client) cleanup(kind, id string, release func()) {
	c.t.Helper()
	done := c.track(kind, id)
	c.t.Cleanup(func() {
		release()
		done()
	})
}

func (c client) cleanupDelete(kind, id, path string) {
	c.t.Helper()
	c.cleanup(kind, id, func() { c.ok("DELETE", path, nil) })
}

func (c client) enableMCP() {
	c.t.Helper()
	path := studio + "/mcp/access/"
	if c.get(path + "status")["enabled"] != true {
		c.cleanup(
			"access",
			"disabled",
			func() { c.ok("PUT", path+"enabled", obj{"enabled": false}) },
		)
		c.ok("PUT", path+"enabled", obj{"enabled": true})
	}
}

func (c client) draft(steps ...obj) obj {
	if len(steps) == 0 {
		steps = []obj{
			{
				"id":       "echo",
				"type":     "activity",
				"activity": "runloom.echo",
				"with":     obj{"value": "${input.value}", "execution": "${run.run_id}"},
			},
		}
	}
	d := obj{
		"schema_version": "1.0",
		"id":             c.id,
		"version":        0,
		"name":           c.id,
		"trigger":        obj{"type": "manual"},
		"input_schema":   obj{"type": "object"},
		"steps":          steps,
	}
	if steps[0]["id"] == "echo" {
		d["output"] = "${steps.echo.output}"
	}
	return d
}

func (c client) save(steps ...obj) {
	c.t.Helper()
	c.record(c.id)
	c.ok("POST", defs, c.draft(steps...))
}

func (c client) publish() {
	c.t.Helper()
	require.Equal(c.t, float64(1), c.post(defs+"/"+c.id+"/publish", obj{})["version"])
}

func (c client) start() string {
	c.t.Helper()
	res := c.post(runs, obj{"definition_id": c.id, "input": obj{"value": c.id}})
	id, ok := res["workflow_id"].(string)
	require.True(c.t, ok && id != "")
	c.cleanup("run", id, func() {
		if c.get(runs + "/" + id)["temporal_status"] == "running" {
			c.ok("POST", runs+"/"+id+"/cancel", obj{})
		}
	})
	return id
}

func (c client) wait(id, expected string) obj {
	c.t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for {
		v := c.get(runs + "/" + id)
		s, _ := v["state"].(obj)
		if expected == "waiting_approval" && s["waiting_approval"] != nil {
			return v
		}
		if v["temporal_status"] == expected ||
			(expected == "paused" || expected != "waiting_approval" &&
				strings.HasPrefix(expected, "waiting_")) &&
				s["status"] == expected {
			return v
		}
		if time.Now().After(deadline) ||
			strings.Contains(
				" failed completed canceled cancelled terminated timed_out ",
				" "+text(v, "temporal_status")+" ",
			) {
			c.t.Fatalf(
				"run %s expected %s, observed %v / %v",
				id,
				expected,
				v["temporal_status"],
				s["status"],
			)
		}
		time.Sleep(300 * time.Millisecond)
	}
}
func text(m obj, key string) string { v, _ := m[key].(string); return v }

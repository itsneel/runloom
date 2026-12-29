package api

import (
	"errors"
	"net/http"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/debugger"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

type nodeTest struct {
	debugSnapshot
	NodeID string         `json:"node_id"`
	Steps  map[string]any `json:"steps"`
	Mode   string         `json:"mode"`
	Mock   map[string]any `json:"mock"`
}

type nodeResponse struct {
	debugger.NodeResult
	Policy      policyResult `json:"policy"`
	Fingerprint string       `json:"fingerprint"`
}

func (s *Server) testNode(w http.ResponseWriter, r *http.Request) {
	if !debugEditor(r) {
		writeError(w, 403, access.ErrForbidden)
		return
	}
	var req nodeTest
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeError(w, 422, err)
		return
	}
	if (req.Mode != "" && req.Mode != "dry_run" && req.Mode != "mocked") ||
		(req.Mode == "mocked") != (req.Mock != nil) {
		writeError(w, 422, errors.New("choose dry_run or provide a mock in mocked mode"))
		return
	}
	g := s.inspectDraft(r, req.debugSnapshot, false)
	var step model.Step
	count := 0
	debugSteps(model.ExecutionSteps(g.root), func(n model.Step) {
		if n.ID == req.NodeID {
			step = n
			count++
		}
	})
	if count != 1 || step.ID == "" || !g.valid {
		writeError(w, 422, errors.New("check the workflow and select a valid node"))
		return
	}
	ctx := r.Context()
	team := r.Header.Get("X-Runloom-Team")
	input, err := debugger.Sanitize(req.Input)
	if err != nil {
		writeError(w, 422, err)
		return
	}
	steps, err := debugger.Sanitize(req.Steps)
	if err != nil {
		writeError(w, 422, err)
		return
	}
	vals := definition.Context{Input: input, Steps: steps}
	node := debugger.NodeRequest{Step: step}
	if req.Mock != nil {
		fixture, e := debugger.Pin(
			debugger.Binding{
				Team:        team,
				Owner:       requestActor(r, ""),
				Draft:       g.root.ID,
				Occurrence:  step.ID,
				Fingerprint: g.Fingerprint,
			},
			req.Mock,
		)
		if e != nil {
			writeError(w, 422, e)
			return
		}
		node.Mock = fixture.Result
	}
	policy := policyResult{"passed", "simulated", "No external effects."}
	if step.HTTP != nil {
		safe, e := debugger.PreviewStep(step)
		if e != nil {
			writeError(w, 422, e)
			return
		}
		out, e := s.preview(ctx, team, safe, vals.Value())
		if e != nil {
			policy = policyResult{
				"unverified",
				"worker_unavailable",
				"Request preview unavailable.",
			}
		} else {
			policy = out.policyResult
			node.Preview = out.Preview
		}
	} else {
		vals.Env = g.environment
	}
	node.Values = vals.Value()
	result := debugger.EvaluateNode(ctx, node)
	writeJSON(w, 200, nodeResponse{NodeResult: result, Policy: policy, Fingerprint: g.Fingerprint})
}

package engine

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

// A group owns its suspended parent until every selected branch has
// settled. The ready list is ordered by definition, never completion time.
type debugGroup struct {
	parent                           *debugCursor
	remaining                        int
	output                           map[string]any
	childOutput                      any
	items, results                   []any
	iterationIndex, maximum, seconds int
	failure                          string
}

func (s *debugSession) boundary(kind string) bool {
	if !s.nested {
		return false
	}
	switch kind {
	case "subworkflow", "condition", "parallel", "foreach", "guard", "repeat", "decision",
		"signal", "pause", "callback", "approval", "wait":
		return true
	}
	return false
}

func (s *debugSession) advance(ctx workflow.Context, cmd DebugCommand) {
	root := s.cursor.next
	for !s.terminal() {
		if len(s.state.History) >= 128 || !workflow.Now(ctx).Before(s.deadline) {
			s.finish("expired", "session_limit")
			return
		}
		c := s.cursor
		if s.boundary(c.next.Type) {
			s.enter(c, cmd)
		} else {
			s.evaluateBatch(ctx, cmd)
		}
		if s.state.Status != "running" {
			return
		}
		if len(s.ready) == 0 {
			s.finish("completed", "")
			return
		}
		next := s.ready[0]
		for _, candidate := range s.ready {
			if candidate.next.Status != "pending" {
				s.selectCursor(candidate)
				s.state.Status, s.state.Error = candidate.next.Status, candidate.next.Error
				return
			}
		}
		for _, candidate := range s.ready {
			if s.marked(candidate) {
				s.selectCursor(candidate)
				return
			}
		}
		inside := false
		if cmd.Action == "step_over" || cmd.Action == "step_into" {
			for _, candidate := range s.ready {
				if strings.HasPrefix(candidate.next.Path, root.Path+"/") {
					next = candidate
					inside = true
					break
				}
			}
		}
		s.selectCursor(next)
		if cmd.Action != "continue" && (cmd.Action != "step_over" || !inside) {
			return
		}
		s.state.Status = "running"
	}
}

func (s *debugSession) marked(c *debugCursor) bool {
	return slices.Contains(s.state.Breakpoints, c.next.NodeID) ||
		slices.Contains(s.state.Breakpoints, c.next.ID)
}

func (s *debugSession) evaluateBatch(ctx workflow.Context, cmd DebugCommand) {
	batch := []*debugCursor{s.cursor}
	// Only Continue fans out. Step targets one selected branch. New commands
	// cannot race the join while futures from this dispatch are settling.
	if cmd.Action == "continue" {
		for _, r := range s.ready {
			if r != s.cursor && !s.marked(r) && !s.boundary(r.next.Type) && len(batch) < 8 &&
				len(s.state.History)+len(batch) < 128 {
				batch = append(batch, r)
			}
		}
	}
	var futures []func() DebugEvaluation
	for _, c := range batch {
		step := c.steps[c.index]
		mock := s.input.Mocks[c.next.ID]
		if mock == nil && c.next.Path == s.input.ID+"/"+step.ID && c.next.Attempt == 1 {
			mock = s.input.Mocks[step.ID]
		}
		e := DebugEval{
			Session:    s.input,
			Step:       step,
			Occurrence: c.next.ID,
			Values:     c.values.Value(),
			Mock:       mock,
		}
		if cmd.Action == "mock" {
			if replacement, ok := cmd.Value.(map[string]any); ok {
				e.Mock = replacement
			}
		}
		if cmd.Action == "authorize" {
			if token, ok := cmd.Value.(string); ok {
				e.Authorization = token
				e.Revision = cmd.ExpectedRevision
			}
		}
		futures = append(futures, s.dispatch(ctx, e))
		c.next.Status = "running"
		s.record(c.next, DebugEvaluation{Status: "running"})
		if s.terminal() {
			break
		}
	}
	for i, resolve := range futures {
		c := batch[i]
		out := resolve()
		s.record(c.next, out)
		if s.terminal() {
			continue
		}
		if out.Status == "failed" && s.handleGuard(c, out) {
			continue
		}
		if out.Status != "completed" {
			c.next.Status, c.next.Error = out.Status, out.Error
			c.next.Retryable = out.Retryable && out.Origin != "live" && out.Status == "failed"
			continue
		}
		value := out.Output
		if value == nil {
			value = out.Result
		}
		s.complete(c, value)
	}
}

func (s *debugSession) block(c *debugCursor, reason string) {
	s.record(c.next, DebugEvaluation{Status: "blocked", Error: reason})
	if s.terminal() {
		return
	}
	s.selectCursor(c)
	s.state.Status, s.state.Error = "blocked", reason
}

func (s *debugSession) enter(c *debugCursor, cmd DebugCommand) {
	step := c.steps[c.index]
	group := &debugGroup{parent: c, output: map[string]any{}}
	var children []*debugCursor
	add := func(branch string, steps []model.Step, values definition.Context) *debugCursor {
		child := &debugCursor{
			path:   c.next.Path + "/" + branch,
			group:  group,
			steps:  steps,
			values: values,
		}
		children = append(children, child)
		return child
	}
	switch step.Type {
	case "wait", "approval", "signal", "callback", "pause":
		s.wait(c, cmd)
		return
	case "subworkflow":
		key := definition.DefinitionKey(step.DefinitionID, step.Version)
		child, ok := s.input.Children[key]
		if !ok || step.Version < 1 || child.Version != step.Version ||
			child.ID != step.DefinitionID ||
			child.Kind != "child" {
			s.block(c, "missing_pinned_child")
			return
		}
		resolved, err := definition.Resolve(step.With, c.values.Value())
		input, ok := resolved.(map[string]any)
		if err != nil || !ok {
			s.block(c, "invalid_child_input")
			return
		}
		group.childOutput = child.Output
		add(key, child.Steps, definition.Context{Input: input, Steps: map[string]any{}})
	case "condition":
		if step.If == nil {
			s.block(c, "invalid_condition")
			return
		}
		matched, err := definition.Evaluate(step.If, c.values.Value())
		if err != nil {
			s.block(c, "unresolved_condition")
			return
		}
		branch, steps := "else", step.Else
		if matched {
			branch, steps = "then", step.Then
		}
		group.output = map[string]any{"branch": branch, "matched": matched}
		if len(steps) > 0 {
			add(branch, steps, c.values)
		}
	case "parallel":
		if len(step.Branches) < 1 || len(step.Branches) > 16 || step.ContinueOnError {
			s.block(c, "unsupported_parallel")
			return
		}
		for _, b := range step.Branches {
			local := c.values
			local.Steps = maps.Clone(c.values.Steps)
			add("branch/"+b.ID, b.Steps, local).branch = b.ID
		}
	case "guard":
		if len(step.Branches) != 2 || len(step.Branches[1].Steps) == 0 {
			s.block(c, "invalid_guard")
			return
		}
		group.output["completed"] = true
		add("body", step.Branches[0].Steps, c.values)
	case "repeat":
		cfg := step.Repeat
		if cfg == nil || cfg.Until == nil || len(step.Branches) != 1 ||
			len(step.Branches[0].Steps) == 0 {
			s.block(c, "invalid_repeat")
			return
		}
		limit, _, maxErr := definition.ResolveRepeatBound(
			cfg.MaxIterations,
			c.values.Value(),
			1,
			100,
			false,
		)
		seconds, _, waitErr := definition.ResolveRepeatBound(
			cfg.WaitSeconds,
			c.values.Value(),
			0,
			86400,
			true,
		)
		if maxErr != nil || waitErr != nil {
			s.block(c, "invalid_repeat_bounds")
			return
		}
		group.maximum, group.seconds = limit, seconds
		children = append(children, group.iteration())
	case "foreach":
		if step.ForEach == nil || len(step.Branches) != 1 || step.ContinueOnError {
			s.block(c, "unsupported_loop")
			return
		}
		raw, err := definition.Resolve(step.ForEach.Items, c.values.Value())
		items, itemsErr := definition.DataItems(raw)
		if err != nil || itemsErr != nil || len(items) > 100 {
			s.block(c, "invalid_loop_items")
			return
		}
		group.items = items
		group.results = []any{}
		if len(items) > 0 {
			children = append(children, group.iteration())
		}
	default:
		s.block(c, "unsupported_path")
		return
	}
	if len(s.ready)+len(children) > 32 || len(c.next.Path) > 2048 {
		s.block(c, "path_limit")
		return
	}
	for _, child := range children {
		if len(child.steps) == 0 {
			s.block(c, "empty_path")
			return
		}
		s.prepare(child)
	}
	if len(children) == 0 {
		s.join(group)
		return
	}
	group.remaining = len(children)
	s.record(c.next, DebugEvaluation{Status: "running", Origin: "control"})
	index := slices.Index(s.ready, c)
	s.ready = slices.Replace(s.ready, index, index+1, children...)
}

func (g *debugGroup) iteration() *debugCursor {
	c := g.parent
	local := c.values
	local.Steps = maps.Clone(c.values.Steps)
	i := g.iterationIndex
	local.Loop = map[string]any{"index": i}
	steps := c.steps[c.index].Branches[0].Steps
	if c.next.Type == "foreach" {
		local.Loop["item"] = g.items[i]
	} else if i > 0 && g.seconds > 0 {
		// Reuse debug timer handling. No Temporal timer sleeps for simulated time.
		steps = append(
			[]model.Step{{ID: "$repeat-wait", Type: "wait", Seconds: g.seconds}},
			steps...)
	}
	return &debugCursor{
		group:  g,
		path:   fmt.Sprintf("%s/iteration/%d", c.next.Path, i),
		values: local,
		steps:  steps,
	}
}

func (s *debugSession) complete(c *debugCursor, value any) {
	c.values.Steps[c.next.NodeID] = map[string]any{"output": value}
	c.index++
	if c.next.Type == "end" {
		c.end = value
		c.index = len(c.steps)
	}
	if c.index < len(c.steps) {
		s.prepare(c)
		return
	}
	idx := slices.Index(s.ready, c)
	s.ready = slices.Delete(s.ready, idx, idx+1)
	g := c.group
	if g == nil {
		return
	}
	p := g.parent
	switch p.next.Type {
	case "subworkflow":
		if c.end != nil {
			g.childOutput = c.end
		} else {
			output, err := definition.Resolve(g.childOutput, c.values.Value())
			if err != nil {
				s.block(p, "invalid_child_output")
				return
			}
			g.childOutput = output
		}
	case "parallel":
		var keys []string
		for _, key := range workflow.DeterministicKeys(c.values.Steps) {
			if _, ok := p.values.Steps[key]; !ok {
				keys = append(keys, key)
				p.values.Steps[key] = c.values.Steps[key]
			}
		}
		g.output[c.branch] = map[string]any{"steps": keys}
	case "foreach":
		value, err := definition.Resolve(p.steps[p.index].ForEach.Output, c.values.Value())
		if err != nil {
			s.block(p, "invalid_loop_output")
			return
		}
		g.results = append(g.results, value)
		g.iterationIndex++
		if len(g.results) < len(g.items) {
			next := g.iteration()
			s.prepare(next)
			s.ready = slices.Insert(s.ready, idx, next)
			return
		}
	case "repeat":
		cfg := p.steps[p.index].Repeat
		done, err := definition.Evaluate(cfg.Until, c.values.Value())
		if err != nil {
			s.block(p, "invalid_repeat_condition")
			return
		}
		g.iterationIndex++
		if !done {
			if g.iterationIndex >= g.maximum {
				s.block(p, "iteration_limit")
				return
			}
			next := g.iteration()
			s.prepare(next)
			s.ready = slices.Insert(s.ready, idx, next)
			return
		}
		output, err := definition.Resolve(cfg.Output, c.values.Value())
		if err != nil {
			s.block(p, "invalid_repeat_output")
			return
		}
		g.output = map[string]any{"iterations": g.iterationIndex, "result": output}
	case "guard", "condition":
		if g.failure != "" {
			s.guardFailed(g)
			return
		}
		if c.end != nil {
			p.end = c.end
			p.index = len(p.steps) - 1
		}
	}
	g.remaining--
	if g.remaining == 0 {
		s.ready = slices.Insert(s.ready, idx, p)
		s.join(g)
	}
}

// The guard's recovery branch is only for known failures. A missing
// fixture, an uncertain write or cancellation must never trigger cleanup.
func (s *debugSession) handleGuard(c *debugCursor, out DebugEvaluation) bool {
	g := c.group
	if g == nil || g.parent.next.Type != "guard" {
		return false
	}
	if g.failure != "" {
		s.guardFailed(g)
		return true
	}
	g.failure = out.Error
	if g.failure == "" {
		g.failure = "step_failed"
	}
	p := g.parent
	local := c.values
	local.Failure = map[string]any{"type": "StepFailed"}
	next := &debugCursor{
		group:  g,
		path:   p.next.Path + "/on_error",
		steps:  p.steps[p.index].Branches[1].Steps,
		values: local,
	}
	s.prepare(next)
	s.ready[slices.Index(s.ready, c)] = next
	return true
}

func (s *debugSession) guardFailed(g *debugGroup) {
	s.record(g.parent.next, DebugEvaluation{Status: "failed", Error: g.failure, Origin: "control"})
	if !s.terminal() {
		s.selectCursor(g.parent)
		s.state.Status, s.state.Error = "failed", g.failure
	}
}

func (s *debugSession) join(g *debugGroup) {
	c := g.parent
	var output any = g.output
	switch c.next.Type {
	case "foreach":
		output = g.results
	case "subworkflow":
		output = g.childOutput
	}
	if !debugBounded(output, DebugValueLimit) {
		s.block(c, "output_limit")
		return
	}
	result, ok := output.(map[string]any)
	if !ok {
		result = map[string]any{"output": output}
	}
	s.record(c.next, DebugEvaluation{Status: "completed", Origin: "control", Result: result})
	s.complete(c, output)
}

func validDebugEvent(kind string, value map[string]any) bool {
	switch kind {
	case "approval":
		_, ok := value["approved"].(bool)
		if comment, exists := value["comment"]; exists {
			if _, isString := comment.(string); !isString {
				return false
			}
		}
		return ok
	case "wait":
		return len(value) == 0
	case "signal", "callback", "pause":
		return true
	}
	return false
}

func (s *debugSession) wait(c *debugCursor, cmd DebugCommand) {
	step := c.steps[c.index]
	preview := map[string]any{
		"signal_name":  step.SignalName,
		"callback_key": step.CallbackKey,
		"seconds":      step.Seconds,
		"prompt":       step.Prompt,
	}
	if cmd.Action != "provide" {
		s.record(c.next, DebugEvaluation{Status: "waiting", Origin: "simulated", Preview: preview})
		if s.terminal() {
			return
		}
		s.state.Status, s.state.WaitingFor = "waiting", step.Type
		return
	}
	value, ok := cmd.Value.(map[string]any)
	if !ok {
		s.block(c, "invalid_event")
		return
	}
	output := map[string]any{"actor": "debug"}
	switch step.Type {
	case "wait":
		output = map[string]any{"waited_seconds": step.Seconds}
	case "approval":
		output["approved"] = value["approved"]
		if comment, present := value["comment"].(string); present {
			output["comment"] = comment
		}
	default:
		output["payload"] = value
		if step.Type == "signal" {
			output["signal_name"] = step.SignalName
		}
	}
	s.record(
		c.next,
		DebugEvaluation{Status: "completed", Origin: "simulated", Preview: preview, Result: output},
	)
	s.complete(c, output)
}

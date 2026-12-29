package api

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/client"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/debugger"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

var debugMapping = regexp.MustCompile(`^\$\{[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*\}`)

type policyResult struct {
	Status  string `json:"status"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type previewResult struct {
	policyResult
	Preview map[string]any `json:"preview"`
}

type debugDiagnostic struct {
	Category string `json:"category"`
	Code     string `json:"code"`
	Severity string `json:"severity"`
	NodePath string `json:"node_path"`
	Field    string `json:"field"`
	Message  string `json:"message"`
	Action   string `json:"action"`
}

type debugReport struct {
	Status      string            `json:"status"`
	Diagnostics []debugDiagnostic `json:"diagnostics"`
	Fingerprint string            `json:"fingerprint"`
}

type debugSnapshot struct {
	Definition model.Definition `json:"definition"`
	Input      map[string]any   `json:"input"`
}

type checkedGraph struct {
	debugReport
	root              model.Definition
	children          map[string]model.Definition
	environmentDigest string
	environment       map[string]any
	valid             bool
}

func (g *checkedGraph) add(category, code, node, field, message string) {
	g.Status = "blocked"
	g.Diagnostics = append(
		g.Diagnostics,
		debugDiagnostic{category, code, "error", node, field, message, "Open node"},
	)
}

func debugEditor(r *http.Request) bool {
	role := r.Context().Value(teamRoleKey{})
	return (role == "editor" || role == "admin") && r.Header.Get("X-Runloom-Team") != "" &&
		requestActor(r, "") != ""
}

func (s *Server) debugChecks(w http.ResponseWriter, r *http.Request) {
	if !debugEditor(r) {
		writeError(w, 403, access.ErrForbidden)
		return
	}
	var req debugSnapshot
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeError(w, 422, err)
		return
	}
	g := s.inspectDraft(r, req, true)
	if publishPolicy() == "required" && g.Status == "unverified" {
		g.add(
			"destinations",
			"verification_required",
			"",
			"http.url",
			"Retry when a worker is available.",
		)
	}
	writeJSON(w, 200, g.debugReport)
}

func debugSteps(steps []model.Step, visit func(model.Step)) {
	for _, n := range steps {
		debugSteps(n.Then, visit)
		debugSteps(n.Else, visit)
		for _, branch := range n.Branches {
			debugSteps(branch.Steps, visit)
		}
		n.Then = nil
		n.Else = nil
		n.Branches = nil
		visit(n)
	}
}

func checkMappings(d model.Definition, known map[string]bool) bool {
	valid := true
	definition.InspectMappings(d, func(text string) {
		for {
			i := strings.Index(text, "${")
			if i < 0 {
				return
			}
			m := debugMapping.FindString(text[i:])
			if m == "" {
				valid = false
				return
			}
			ref := strings.Split(m[2:len(m)-1], ".")
			if ref[0] == "steps" && len(ref) > 1 && !known[ref[1]] {
				valid = false
			}
			text = text[i+len(m):]
		}
	})
	return valid
}

// inspectDraft never saves or reserves a draft. The fingerprint binds a result to
// the input, resolved child graph and team configuration, independently of mocks.
func (s *Server) inspectDraft(r *http.Request, req debugSnapshot, probe bool) checkedGraph {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	return s.readDebugGraph(r.WithContext(ctx), req, probe)
}

func (s *Server) readDebugGraph(r *http.Request, req debugSnapshot, probe bool) checkedGraph {
	g := checkedGraph{debugReport: debugReport{Status: "passed", Diagnostics: []debugDiagnostic{}}}
	ctx := r.Context()
	team := r.Header.Get("X-Runloom-Team")
	if req.Input == nil {
		req.Input = map[string]any{}
	}
	req.Definition.Version = 0
	//nolint:contextcheck // Prompt lookup reads the bounded context directly from r.
	root, err := s.hydratePrompts(r, req.Definition)
	if err == nil {
		root, err = definition.NormalizeDraftSnapshot(root)
	}
	if err != nil {
		g.add(
			"definition",
			"invalid_definition",
			"",
			"definition",
			"Check workflow fields and prompt references.",
		)
		for _, issue := range definition.NodeIssues(req.Definition, nil) {
			g.add(
				"definition",
				"invalid_node",
				issue.NodeID,
				issue.Path,
				"Check the node type and required fields.",
			)
		}
		root = req.Definition
	} else {
		g.valid = true
	}
	g.root = root
	//nolint:contextcheck // The child resolver closes over the same bounded request.
	g.children, err = definition.ResolveDraftDependencies(root, s.draftChildLookup(r, nil), nil)
	if err != nil && g.valid {
		g.add(
			"children",
			"invalid_child",
			"",
			"version",
			"Verify child versions and circular references.",
		)
		g.valid = false
	}
	environment, credentials, envErr := s.modules.Projects.EnvironmentSettings(ctx)
	g.environment = environment
	g.environmentDigest = debugger.EnvironmentDigest(environment, credentials)
	if envErr != nil {
		g.add("resources", "unavailable", "", "env", "Team variables unavailable.")
	}
	var refs access.State
	if s.spotlightDirectory != nil {
		refs, _, err = s.spotlightDirectory.Module("secrets").ReadOwned(ctx)
		if err != nil {
			g.add(
				"resources",
				"unavailable",
				"",
				"resources",
				"Team connection metadata unavailable.",
			)
		}
	}
	retired, err := s.modules.Catalog.Retirements(ctx)
	if err != nil {
		g.add("children", "unavailable", "", "version", "Cannot verify retired workflows.")
	}
	revisions := map[string]any{}
	destinations := map[string]policyResult{}
	inspect := func(d model.Definition, prefix string) {
		nodes := model.ExecutionSteps(d)
		known := map[string]bool{}
		debugSteps(nodes, func(n model.Step) { known[n.ID] = true })
		check := func(one model.Definition, path string) {
			if !checkMappings(one, known) {
				g.add(
					"definition",
					"invalid_expression",
					path,
					"expression",
					"Invalid expression or unknown step reference.",
				)
			}
			resource := func(kind, name string) {
				key := team + "/" + name
				switch kind {
				case "variable", "optional variable":
					v, e := definition.Lookup(name, map[string]any{"env": g.environment})
					if e != nil && kind == "variable" {
						g.add(
							"resources",
							"missing_variable",
							path,
							"env",
							"Missing team variable "+name,
						)
					}
					revisions["var/"+name] = []any{v, credentials[strings.TrimPrefix(name, "env.")]}
				case "secret":
					secret, ok := refs.Secrets[key]
					if !ok || secret.TeamID != team {
						g.add(
							"resources",
							"missing_secret",
							path,
							"secret",
							"Missing team secret "+name,
						)
					}
					revisions["secret/"+name] = secret.UpdatedAt
				case "connection", "slack connection", "vector", "oauth":
					c, ok := refs.Connections[key]
					if !ok || !c.Connection.Enabled || c.TeamID != team ||
						(kind == "slack connection" && c.Connection.Provider != "slack") {
						g.add(
							"resources",
							"invalid_connection",
							path,
							"connection_id",
							"Missing or disabled connection "+name,
						)
					}
					revisions["connection/"+name] = c.Connection
				case "storage", "review storage", "callback storage":
					c, ok := refs.ResolveStorage(team, name)
					if !ok || (kind != "storage" && !c.Connection.Writable) {
						g.add(
							"resources",
							"invalid_storage",
							path,
							"connection_id",
							"Check storage connection "+name,
						)
					}
					revisions["storage/"+name] = c.Connection
				}
			}
			allRefs(one, resource)
			for _, n := range one.Steps {
				if n.VectorSearch != nil {
					resource("vector", n.VectorSearch.ConnectionID)
				}
				if n.HTTP == nil {
					continue
				}
				if ref := credentials[definition.HTTPBaseVariable(n.HTTP.URL)]; ref.Valid() {
					resource("secret", ref.Secret)
					if activities.ConflictsWithPrivateAuth(*n.HTTP) {
						g.add(
							"resources", "private_auth_conflict", path, "http.headers",
							"Configure private authentication on the URL variable only.",
						)
					}
				}
				if n.HTTP.OAuthConnection != "" {
					resource("oauth", n.HTTP.OAuthConnection)
				}
			}
		}
		check(model.Definition{Output: d.Output}, prefix)
		debugSteps(nodes, func(n model.Step) {
			path := prefix + n.ID
			check(model.Definition{Steps: []model.Step{n}}, path)
			if n.Type == "subworkflow" {
				_, inactive := retired[n.DefinitionID]
				if _, ok := g.children[definition.DefinitionKey(n.DefinitionID, n.Version)]; !ok ||
					inactive {
					g.add(
						"children",
						"invalid_child",
						path,
						"version",
						"Child workflow version unavailable or retired.",
					)
				}
			}
			if n.HTTP != nil && probe && g.valid {
				g.checkHost(ctx, s, team, n, path, destinations)
			}
		})
		if len(d.Webhooks) > 0 && s.checkSubscriptions(r, d) != nil {
			g.add(
				"resources",
				"invalid_webhook",
				prefix,
				"webhooks",
				"Check webhook subscriptions.",
			)
		}
	}
	inspect(root, "")
	for _, key := range slices.Sorted(maps.Keys(g.children)) {
		inspect(g.children[key], key+"/")
	}
	g.Fingerprint = digest([]any{team, root, req.Input, g.children, revisions})
	return g
}

func (s *Server) preview(
	ctx context.Context,
	team string,
	n model.Step,
	values map[string]any,
) (previewResult, error) {
	var out previewResult
	if s.temporal == nil {
		return out, errors.New("no preview worker")
	}
	input := activities.DebugPreviewInput{TeamID: team, Step: n, Values: values}
	run, err := s.temporal.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                       "debug-preview-" + uuid.NewString(),
		TaskQueue:                activities.DebugTaskQueue(s.taskQueue),
		WorkflowExecutionTimeout: 10 * time.Second,
	}, "RunloomDebugPreviewWorkflow", input)
	if err != nil {
		return out, err
	}
	err = run.Get(ctx, &out)
	return out, err
}

// For preflight only the origin matters. Do not persist query strings, request
// bodies, sample data or header values in a destination check.
func (g *checkedGraph) checkHost(
	ctx context.Context,
	s *Server,
	team string,
	n model.Step,
	path string,
	cache map[string]policyResult,
) {
	origin, err := definition.HTTPOrigin(n.HTTP.URL)
	if name := definition.HTTPBaseVariable(n.HTTP.URL); name != "" {
		origin = "${env." + name + "}/"
		err = nil
	}
	if err != nil {
		g.add(
			"destinations",
			"invalid_url",
			path,
			"http.url",
			"Check URL scheme, hostname and port.",
		)
		return
	}
	p, ok := cache[origin]
	if !ok {
		p = policyResult{
			"unverified",
			"worker_unavailable",
			"Destination could not be verified by a worker.",
		}
		if len(cache) < 20 && ctx.Err() == nil {
			minimal := model.Step{
				ID:   n.ID,
				Type: n.Type,
				HTTP: &model.HTTPRequest{URL: origin, Method: "GET"},
			}
			if out, e := s.preview(
				ctx,
				team,
				minimal,
				map[string]any{},
			); e == nil &&
				out.Status != "" {
				p = out.policyResult
			}
		}
		cache[origin] = p
	}
	if p.Status == "passed" {
		return
	}
	if p.Status == "blocked" {
		g.add("destinations", p.Code, path, "http.url", p.Message)
		return
	}
	if g.Status == "passed" {
		g.Status = "unverified"
	}
	g.Diagnostics = append(
		g.Diagnostics,
		debugDiagnostic{"destinations", p.Code, "warning", path, "http.url", p.Message, "Retry"},
	)
}

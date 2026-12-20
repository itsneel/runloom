package mcp

import "strings"

type object = map[string]any

// A trailing ? marks an optional argument. Tool schemas and the advertised
// argument names come from one table, independent of transport implementation.
var tools = []Tool{
	{
		"list_webhook_events",
		"webhooks:read",
		"Get supported outbound event names, optional payload fields and a subscription example.",
		nil,
	},
	{
		"list_webhook_destinations",
		"webhooks:read",
		"Find existing team destinations by ID, name and status for " +
			"definition.webhooks. Never invent IDs.",
		nil,
	},
	{
		"get_webhook_destination",
		"webhooks:read",
		"Inspect a destination by ID in name. Excludes signing keys and credentials.",
		[]string{"name"},
	},
	{
		"create_webhook_destination",
		"webhooks:write",
		"Create a shared destination with value {name,url,authentication}. Signing " +
			"keys are never returned. Have a team admin rotate and share the key in Studio " +
			"before subscribing.",
		[]string{"value"},
	},
	{
		"update_webhook_destination",
		"webhooks:write",
		"Admin only. Pass destination ID in name and the complete destination " +
			"including revision in value.",
		[]string{"name", "value"},
	},
	{
		"test_webhook_destination",
		"webhooks:test",
		"Send a real HTTP test to the destination ID in name.",
		[]string{"name"},
	},
	{
		"list_webhook_deliveries",
		"webhooks:read",
		"List attempts for one Temporal run_id supplied in run. Pass numeric offset in after.",
		[]string{"run", "after?"},
	},
	{
		"get_webhook_delivery",
		"webhooks:read",
		"Supply Temporal run_id in run and delivery ID in name. Payload requires " +
			"runs:read as well.",
		[]string{"run", "name"},
	},
	{
		"retry_webhook_delivery",
		"webhooks:replay",
		"Retry a waiting delivery. Supply Temporal run_id in run and delivery ID in name.",
		[]string{"run", "name"},
	},
	{
		"replay_webhook_delivery",
		"webhooks:replay",
		"Resend the stored event to its original destination. Pass Temporal run_id in " +
			"run, delivery ID in name and UUID idempotency_key.",
		[]string{"run", "name", "idempotency_key"},
	},
	{
		"get_workflow_contract",
		"",
		"Get the installed workflow JSON Schema including triggers, signal handlers, " +
			"input schema and nested steps.",
		nil,
	},
	{"list_node_types", "", "List installed workflow step types.", nil},
	{
		"get_node_definition",
		"",
		"Inspect a step type's fields, input expressions, example and output.",
		[]string{"type"},
	},
	{
		"list_review_groups",
		"drafts:read",
		"List active review group IDs in this team. Use a returned ID as an Approval " +
			"node's review_group.",
		nil,
	},
	{
		"list_storage_connections",
		"connections:read",
		"List available team storage connections with IDs, names, providers and write " +
			"access. For a review_upload.connection_id choose an item with writable=true.",
		nil,
	},
	{"list_projects", "drafts:read", "List accessible projects with IDs and names.", nil},
	{
		"list_workflows",
		"drafts:read",
		"List draft and published workflows by project. Select matching names; ask when ambiguous.",
		[]string{"project?"},
	},
	{
		"get_draft",
		"drafts:read",
		"Read a saved draft and its revision for subsequent edits.",
		[]string{"workflow"},
	},
	{
		"validate_draft",
		"drafts:read",
		"Validate a workflow definition without saving it.",
		[]string{"definition"},
	},
	{
		"create_draft",
		"drafts:write",
		"Create an independent workflow. Runloom generates its ID. Optional layout " +
			"supports notes and sections as described by save_draft.",
		[]string{"project", "definition"},
	},
	{
		"save_draft",
		"drafts:write",
		"Save the edited definition using the revision from get_draft. Keeps Studio " +
			"edit locks. Edit layout.notes and layout.sections in the full definition, " +
			"preserving other metadata and layout.positions (default {}). Notes have id, " +
			"title, body (Markdown), color, position {x,y}, width (180-720), height " +
			"(96-640) and optional pin (node ID, makes position relative). Sections have " +
			"id, title, color, members (node IDs in only one section), optional collapsed. " +
			"Use amber, violet, mint, blue, rose or slate. Annotation IDs follow node ID " +
			"syntax.",
		[]string{"workflow", "revision", "definition"},
	},
	{
		"add_node",
		"drafts:write",
		"Append a node to the main path, or insert after node_id in its own branch or " +
			"signal handler.",
		[]string{"workflow", "revision", "node", "node_id?"},
	},
	{
		"update_node",
		"drafts:write",
		"Replace the node with this ID, including its branches. Keep its ID.",
		[]string{"workflow", "revision", "node_id", "node"},
	},
	{
		"remove_node",
		"drafts:write",
		"Remove the node with this ID and its nested steps from the reviewed draft.",
		[]string{"workflow", "revision", "node_id"},
	},
	{
		"test_draft",
		"drafts:test",
		"Execute the exact saved draft. Configured activities have real effects. Use " +
			"workflow_id for get_run. run_id identifies the Temporal execution.",
		[]string{"workflow", "revision", "input?"},
	},
	{
		"publish_draft",
		"workflows:publish",
		"Explicitly publish the reviewed draft revision as an immutable version.",
		[]string{"workflow", "revision"},
	},
	{
		"export_release",
		"drafts:read",
		"Export an exact published workflow version and its dependencies.",
		[]string{"workflow", "version"},
	},
	{
		"preview_transfer",
		"drafts:write",
		"Preview import or duplication using the Studio transfer contract. Select " +
			"create or upgrade. Supply source_id, version, project and name; import " +
			"requires a release.",
		[]string{"transfer"},
	},
	{
		"apply_transfer",
		"drafts:write",
		"Save the reviewed transfer. Include proposed.id and expected from the preview.",
		[]string{"transfer"},
	},
	{
		"list_published",
		"workflows:read",
		"List callable published main versions and input schemas. Pass next_cursor as after.",
		[]string{"limit?", "after?"},
	},
	{
		"start_run",
		"runs:start",
		"Start an exact published version. Retry using the same idempotency_key. Use " +
			"id for get_run. run_id identifies the Temporal execution.",
		[]string{"workflow", "version", "idempotency_key", "input?"},
	},
	{
		"list_runs",
		"runs:read",
		"List team runs in the personal connection’s project scope, newest first. " +
			"Service accounts see their own granted runs. Each item has id and, when known," +
			" the recorded Temporal run_id. Pass next_cursor as after.",
		[]string{"limit?", "after?"},
	},
	{
		"get_run",
		"runs:read",
		"Inspect status, Temporal run_id when available and permitted results. Failed " +
			"runs include failure.error_code, failure.message and failure.step_id when " +
			"known. Pass id from start_run or list_runs, or workflow_id from test_draft.",
		[]string{"run"},
	},
	{
		"cancel_run",
		"runs:cancel",
		"Request cancellation using id from start_run or list_runs, or workflow_id " +
			"from test_draft.",
		[]string{"run"},
	},
}

var configurationInput = map[string]string{
	"variables": "Use the variable key as name. Supply any JSON value on create or update.",
	"secrets": "Use the secret name and a string value on create or update. Listing " +
		"returns metadata.",
	"connections": "Use the connection ID as name. On create or update supply a connection " +
		"object with name, provider and enabled status. For Slack use provider slack " +
		"and put the bot token in password. Database providers require their host, " +
		"port, database, username, password, access and TLS settings.",
}

func init() {
	for _, item := range []struct{ resource, singular string }{
		{"variables", "variable"},
		{"secrets", "secret"},
		{"connections", "connection"},
	} {
		tools = append(
			tools,
			Tool{
				"list_" + item.resource,
				item.resource + ":read",
				"List team " + item.resource + ". Credential values are excluded.",
				nil,
			},
		)
		for _, action := range []string{"create", "update", "delete"} {
			fields := []string{"name"}
			if action != "delete" {
				fields = append(fields, "value")
			}
			tools = append(
				tools,
				Tool{
					action + "_" + item.singular,
					item.resource + ":" + action,
					action + " a team " + item.singular + ". " + configurationInput[item.resource],
					fields,
				},
			)
		}
	}
}

func schema(fields []string) object {
	props := object{}
	required := []string{}
	for _, f := range fields {
		key := strings.TrimSuffix(f, "?")
		if key == f {
			required = append(required, key)
		}
		kind := "string"
		switch key {
		case "version", "limit":
			kind = "integer"
		case "definition", "input", "transfer", "node":
			kind = "object"
		case "value":
			props[key] = object{}
			continue
		}
		props[key] = object{"type": kind}
	}
	return object{
		"type":                 "object",
		"properties":           props,
		"required":             required,
		"additionalProperties": false,
	}
}

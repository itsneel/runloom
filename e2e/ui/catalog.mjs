// Each row has a stable ID so an individual failure can be replayed on a fresh page.
// Field edits use the rendered labels. Nothing reaches into Angular state.
export const types = {
  activity: "Action",
  approval: "Approval",
  callback: "Callback",
  code: "Custom Code",
  collection: "Collection",
  condition: "Decision",
  database: "Database",
  decision: "AI Decision",
  email: "Email",
  end: "End workflow",
  fail: "Fail workflow",
  file: "File operation",
  foreach: "For Each",
  guard: "Failure handler",
  http: "External API",
  integration: "Integration",
  llm: "AI / LLM",
  merge: "Merge",
  parallel: "Parallel",
  pause: "Pause",
  repeat: "Repeat until",
  signal: "Wait for Signal",
  subworkflow: "Subworkflow",
  transform: "Transform",
  wait: "Wait",
};
const fields = {
  activity: { Timeout: "77", Retries: "2", "Input data": '{"count":2}' },
  approval: {
    "Review group optional": "finance",
    "Question for approver": "Approve the invoice?",
    "Timeout in seconds optional": "150",
  },
  callback: {
    "Callback key": "shipment.sent",
    "Waiting message": "Await the shipment",
    "Timeout in seconds optional": "280",
    "Accept files from the calling service": "toggle",
  },
  code: {
    "JavaScript code": "return {sum: 42};",
    "JavaScript mapped input": '{"value":5}',
  },
  collection: { "Data source": "${input.invoices}" },
  condition: {
    "Condition value": "${input.amount}",
    "Condition comparison value": "42",
  },
  database: { "Database SQL": "SELECT 2", "Database row limit": "42" },
  decision: {
    "Decision model": "test-model",
    "System instructions": "Select the shipping team",
    "Prompt and context": "Choose a route",
  },
  email: {
    "Email To": "invoices@example.com",
    "Email CC": "copy@example.com",
    "Email BCC": "audit@example.com",
    "Email Reply-To": "returns@example.com",
    "Email subject": "Your receipt",
    "Email text": "Paid",
    "Email HTML": "<strong>Paid</strong>",
  },
  end: { "Completion message": "Approved", "End output": '{"approved":true}' },
  fail: { "Failure reason": "Invalid invoice" },
  file: {
    "Relative path": "payments",
    "Allowed extensions (required)": ".csv",
  },
  foreach: {
    "For Each items": "${input.orders}",
    "For Each concurrency": "4",
    "For Each result": "${loop.index}",
    "Continue other items on error": "toggle",
  },
  http: {
    "API URL": "https://example.com/receipts",
    "API secret name": "receipts",
    "Response headers 1": "X-Request-Id",
    "Visible response keys 1": "page_tokens",
  },
  integration: { "Integration secret": "invoice-token" },
  llm: {
    Model: "test-model",
    "System instructions": "Extract the invoice",
    "Prompt and context": "Find the amount",
    Temperature: "0.5",
    "Max tokens": "1200",
  },
  merge: {
    "Data source": "${input.orders}",
    "Other array": "${input.returns}",
  },
  parallel: {
    "Continue other paths on error": "toggle",
    "Parallel path 1 ID": "first",
    "Parallel path 2 ID": "second",
  },
  pause: {
    "Operator message": "Reconcile records",
    "Maximum pause optional": "360",
  },
  repeat: {
    "Repeat left operand": "${input.retry}",
    "Compare with": "10",
    "Repeat maximum iterations": "6",
    "Repeat wait seconds": "2",
  },
  signal: {
    "Signal name": "release.ready",
    "Waiting message": "Wait for dispatch",
    "Timeout in seconds optional": "120",
    "External only": "toggle",
  },
  subworkflow: {
    "Subworkflow input": '{"customer":"new"}',
    "Maximum duration in seconds": "300",
  },
  transform: {
    "Data source": "${input.customers}",
    "Keep original fields": "toggle",
    "Mapping name 1": "balance",
    "Mapping value 1": "${item.balance}",
    "Default if missing or null": "toggle",
  },
  wait: { "Wait time in seconds": "90" },
};
export const catalog = [];
function add(
  section,
  kind,
  label = "",
  value = "",
  group = "workflow-builder",
  quick = false,
  smoke = false,
) {
  const name = [section, kind, label]
    .filter(Boolean)
    .join("_")
    .replace(/[^a-zA-Z0-9]+/g, "_")
    .replace(/_$/, "");
  catalog.push({ section, kind, label, value, name, group, quick, smoke });
}
for (const [type, title] of Object.entries(types)) {
  const key = "Node_" + type;
  add(key, "Open", title, "", "workflow-builder", true);

  add(key, "KeepEditing");
  add(key, "DiscardId");
  add(key, "Rename");
  for (const [field, value] of Object.entries(fields[type] ?? {}))
    add(key, "Change", field, value);
  add(key, "Json");
  add(key, "Library", title);
  // A terminal node ends the path. Exercise its insertion on a fresh open path.
  add(
    type === "end" || type === "fail" ? "Node_insert_" + type : key,
    "Insert",
    title,
  );
}
function area(section, group, kind, values, quick = false, smoke = false) {
  for (const value of values)
    add(section, kind, value, "", group, quick, smoke);
}
area(
  "Service",
  "consumer",
  "Scope",
  [
    "workflows:read",
    "runs:start",
    "runs:read",
    "runs:cancel",
    "runs:callback",
    "runs:signal",
    "mcp:access",
  ],
  true,
);
area("Service", "consumer", "Grant", ["All", "Draft", "Remove", "Restore"]);
for (const limit of ["Requests per minute", "Concurrent parent runs"])
  area(
    "Service",
    "consumer",
    "Bounds",
    ["0", "1", "10000", "10001"].map((n) => limit + "_" + n),
  );
for (const [resource, actions] of Object.entries({
  drafts: ["read", "write", "test"],
  workflows: ["publish", "read"],
  runs: ["start", "read", "cancel"],
  variables: ["read", "create", "update", "delete"],
  secrets: ["read", "create", "update", "delete"],
  connections: ["read", "create", "update", "delete"],
  webhooks: ["read", "write", "test", "replay"],
}))
  area(
    "Personal",
    "mcp",
    "Permission",
    actions.map((a) => resource + ":" + a),
  );
area(
  "Personal",
  "mcp",
  "Selection",
  ["All", "Clear", "OneRemoved"],
  true,
  true,
);
for (const db of ["postgres", "mysql", "mongodb", "supabase"]) {
  area("Database", "connections", "Defaults", [db], true, true);
  area(
    "Database",
    "connections",
    "Access",
    ["read", "write", "schema"].map((a) => db + "_" + a),
  );
}
area("Database", "connections", "Slack", ["Token", "NoDatabase", "SwitchBack"]);
area("Database", "connections", "Port", ["0", "1", "65535", "65536"]);
for (const provider of ["s3", "azure", "gcs", "nfs"]) {
  area("Storage", "files", "Form", [provider], true);
  area("Storage", "files", "Path", [provider]);
  area("Storage", "files", "Writes", [provider]);
  if (provider !== "nfs")
    area("Storage", "files", "Identity", [provider], true, true);
}
for (const [key, values] of Object.entries({
  Method: ["none", "bearer", "api_key", "basic", "custom", "oauth2"],
  Status: ["active", "suspended", "disabled"],
  "Signed content": ["id_timestamp_body", "timestamp_body", "body"],
  "Signature encoding": ["hex", "base64"],
}))
  area(
    "Hooks",
    "webhooks",
    "Option",
    values.map((v) => key + "_" + v),
    true,
  );
area("Hooks", "webhooks", "Toggle", ["Private", "Sign", "Conflict"]);
area("Hooks", "webhooks", "Headers", ["Plain", "Secret"]);
for (const [key, limit] of Object.entries({
  "Total attempts": 30,
  "Timeout (seconds)": 60,
  "Window (hours)": 72,
}))
  area(
    "Hooks",
    "webhooks",
    "Bounds",
    [0, 1, limit, limit + 1].map((n) => key + "_" + n),
  );
area(
  "History",
  "workflows",
  "Status",
  [
    "running",
    "paused",
    "queued",
    "waiting_signal",
    "waiting_callback",
    "listening",
    "completed",
    "failed",
    "timedout",
    "canceled",
    "terminated",
  ],
  true,
);
area("History", "workflows", "RunType", ["test", "other"]);
area("History", "workflows", "Tag", [
  "project_id",
  "definition_version",
  "source",
  "is_test",
  "definition_id",
  "org_id",
  "team_id",
  "root_execution_id",
  "snapshot_id",
  "namespace",
]);
area("Scheduler", "schedules", "Mode", ["interval", "cron", "once"], true);
area("Scheduler", "schedules", "Minutes", ["0", "1", "525600", "525601"]);
area("Scheduler", "schedules", "Preset", [
  "daily",
  "weekdays",
  "monday",
  "monthly",
]);
area("Scheduler", "schedules", "Toggle", ["Create paused"]);
area("Review", "reviews", "Role", ["reviewer", "review_manager"], true);
area("Review", "reviews", "Email", ["empty", "invalid", "valid"]);
area("Review", "reviews", "Import", ["CSV", "Empty", "WrongExtension"]);
area(
  "Environment",
  "management",
  "Store",
  ["Text", "Object", "Array", "Boolean", "Number", "Url", "Unicode", "Nested"],
  true,
);
area("Environment", "management", "Invalid", [
  "Object",
  "Array",
  "TrailingComma",
  "BareText",
  "BrokenString",
]);

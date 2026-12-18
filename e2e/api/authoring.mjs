import { nodes, node, echo, draft, predicate } from "./nodes.mjs";

export const authoring = [];
const groupFor = (type) =>
  ({
    approval: "reviews",
    callback: "consumer",
    file: "files",
    database: "connections",
    integration: "connections",
    signal: "signals",
    http: "http",
    llm: "ai",
    decision: "ai",
    subworkflow: "workflows",
  })[type] ?? "workflow-builder";
function check(name, body, valid, group = "workflows", quick = false) {
  authoring.push({
    name: (valid ? "Accept" : "Reject") + "_" + name,
    kind: "definition",
    group,
    quick,
    body,
    status: valid ? 200 : 422,
  });
}
function variant(type, label, changes, valid = false, quick = false) {
  const step = node(type);
  if (type === "approval" && (changes.review_fields || changes.review_upload))
    step.review_group = "finance";
  if (changes.review_fields) step.review_form = { mode: "approval" };
  for (const [key, value] of Object.entries(changes)) {
    const parts = key.split("."),
      prop = parts.pop();
    const parent = parts.reduce((v, k) => v[k], step);
    if (value === undefined) delete parent[prop];
    else parent[prop] = value;
  }
  check(type + "_" + label, draft(step), valid, groupFor(type), quick);
}
function limits(type, key, min, max) {
  const name = key.replaceAll(".", "_");
  for (const [label, v, ok] of [
    ["Below", min - 1, false],
    ["Minimum", min, true],
    ["Maximum", max, true],
    ["Above", max + 1, false],
  ])
    variant(type, name + label, { [key]: v }, ok);
}
for (const type of Object.keys(nodes)) {
  check(
    type + "_Basic",
    draft(node(type)),
    type !== "subworkflow",
    groupFor(type),
    true,
  );
}
// Remove the essential control for each node. Validation must fail even in a nested branch.
for (const [type, keys] of Object.entries({
  activity: ["activity"],
  approval: ["prompt"],
  callback: ["callback_key", "prompt"],
  code: ["code", "code.runtime", "code.source"],
  collection: ["data", "data.operation"],
  condition: ["if", "if.operator", "then"],
  database: [
    "database",
    "database.operation",
    "database.connection_id",
    "database.query",
  ],
  decision: ["decision", "decision.mode", "branches", "model", "prompt"],
  email: ["email", "email.to", "email.subject", "email.text"],
  fail: ["message"],
  file: [
    "file",
    "file.operation",
    "file.path",
    "file.connection_id",
    "file.allowed_extensions",
  ],
  foreach: ["foreach", "branches", "foreach.items"],
  guard: ["branches"],
  http: ["http", "http.url", "http.method"],
  integration: ["integration", "integration.operation", "integration.secret"],
  llm: ["model", "prompt"],
  merge: ["data", "data.operation"],
  parallel: ["branches"],
  pause: ["message"],
  repeat: ["repeat", "repeat.until", "repeat.max_iterations", "branches"],
  signal: ["signal_name", "prompt"],
  transform: ["data", "data.operation"],
  wait: ["seconds"],
})) {
  for (const key of keys)
    variant(type, "Missing_" + key.replaceAll(".", "_"), { [key]: undefined });
}
for (const [type, key, min, max] of [
  ["wait", "seconds", 1, 31536000],
  ["http", "timeout_seconds", 1, 900],
  ["activity", "timeout_seconds", 1, 86400],
  ["llm", "temperature", 0, 2],
  ["llm", "max_tokens", 1, 128000],
  ["decision", "temperature", 0, 2],
  ["decision", "max_tokens", 1, 128000],
  ["foreach", "foreach.concurrency", 1, 10],
  ["repeat", "repeat.max_iterations", 1, 100],
  ["repeat", "repeat.wait_seconds", 0, 86400],
  ...["callback", "approval", "pause", "signal"].map((t) => [
    t,
    "timeout_seconds",
    1,
    31536000,
  ]),
])
  limits(type, key, min, max);
for (const type of ["activity", "http", "llm", "decision"]) {
  for (const [field, invalid, max] of [
    [
      "maximum_attempts",
      type === "decision" ? 4 : 101,
      type === "decision" ? 3 : 100,
    ],
    ["backoff_coefficient", 0.5, 100],
    ["initial_interval_seconds", -1, 60],
    ["maximum_interval_seconds", 86401, 86400],
  ]) {
    variant(type, "RetryLimit_" + field, { retry: { [field]: max } }, true);
    variant(type, "RetryInvalid_" + field, { retry: { [field]: invalid } });
  }
}
for (const type of ["approval", "pause", "signal", "callback"]) {
  for (const reason of [
    "fail",
    type === "approval" ? "reject" : type === "pause" ? "resume" : "continue",
    "skip",
  ]) {
    variant(
      type,
      "Timeout_" + reason,
      { timeout_seconds: 20, on_timeout: reason },
      reason !== "skip",
    );
  }
}
for (const [type, cases] of Object.entries({
  activity: {
    Reserved: { activity: "runloom.internal.http" },
    InvalidName: { activity: "bad name" },
    ArrayInput: { with: [1] },
  },
  wait: { Fractional: { seconds: 1.5 }, Text: { seconds: "10" } },
  condition: {
    UnknownPredicate: { "if.operator": "eq" },
    InvalidPredicate: { "if.operator": "greater" },
    EmptyThen: { then: [] },
    DuplicateBranchId: { else: [echo("matched")] },
  },
  parallel: {
    Empty: { branches: [] },
    SameName: { "branches.1.id": "left" },
    NoBody: { "branches.0.steps": [] },
    EmptyId: { "branches.0.id": "" },
  },
  guard: {
    RenamedBody: { "branches.0.id": "start" },
    NoHandler: { "branches.1": undefined },
    RenamedHandler: { "branches.1.id": "catch" },
  },
  foreach: {
    ExtraBody: { branches: nodes.parallel.branches },
    BadConcurrency: { "foreach.concurrency": 1.5 },
  },
  repeat: {
    ExtraBody: { branches: nodes.parallel.branches },
    MissingOperator: { "repeat.until.operator": undefined },
    MalformedCount: { "repeat.max_iterations": "3" },
  },
  signal: {
    InvalidName: { signal_name: "bad name" },
    EmptyName: { signal_name: "" },
  },
  callback: { InvalidKey: { callback_key: "invalid key" } },
  decision: {
    UnknownMode: { "decision.mode": "chat" },
    ManyActions: { "decision.max_actions": 2 },
    MultipleRounds: { "decision.max_rounds": 2 },
    ParallelSingle: { "decision.execution": "parallel" },
    NoDescription: { "branches.0.description": undefined },
  },
  llm: {
    TooLongModel: { model: "x".repeat(201) },
    WrongPromptType: { prompt: 10 },
  },
  database: {
    InvalidLimit: { "database.limit": -1 },
    BadConnection: { "database.connection_id": "Bad name" },
    UnknownOperation: { "database.operation": "create" },
  },
  integration: {
    Unsupported: { "integration.operation": "unknown" },
    InvalidName: { "integration.secret": "bad name" },
  },
  code: {
    InvalidEngine: { "code.runtime": "node" },
    LongSource: { "code.source": "a".repeat(32769) },
  },
  email: {
    BadRecipient: { "email.to": ["bad"] },
    TooMany: { "email.to": Array(101).fill("a@example.org") },
    EmptySubject: { "email.subject": "" },
  },
  transform: {
    InvalidMap: { "data.fields": "value" },
    InvalidType: { "data.fields.0.type": "dictionary" },
    MissingName: { "data.fields.0.name": "" },
  },
  collection: {
    NegativeLimit: { "data.operation": "limit", "data.limit": -1 },
    InvalidOperation: { "data.operation": "drop" },
    NoPredicate: { "data.operation": "filter" },
  },
  merge: {
    NoJoinKey: { "data.operation": "join" },
    UseFilter: { "data.operation": "filter" },
  },
}))
  for (const [name, changes] of Object.entries(cases))
    variant(type, name, changes);

for (const method of [
  "POST",
  "PUT",
  "PATCH",
  "DELETE",
  "OPTIONS",
  "HEAD",
  "TRACE",
  "get",
]) {
  variant(
    "http",
    "Method_" + method,
    { "http.method": method },
    !["TRACE", "get"].includes(method),
  );
}
for (const [label, url, ok] of [
  ["Query", "https://example.com?q=${input.q}", true],
  ["Path", "https://example.com/${input.id}", true],
  ["EnvHost", "${env.ORDERS}/orders", true],
  ["Cleartext", "http://example.com", false],
  ["WrongScheme", "ftp://example.com", false],
  ["NoHost", "https://", false],
  ["UntrustedHost", "https://${input.host}/orders", false],
  ["Relative", "/orders", false],
  ["Credentials", "https://name:pass@example.com", false],
])
  variant("http", label, { "http.url": url }, ok, true);
for (const [name, props, valid] of [
  ["Json", { method: "POST", body: { event: "${input.value}" } }, true],
  ["Idempotency", { headers: { "Idempotency-Key": "${run.run_id}" } }, true],
  [
    "MaxHeaders",
    {
      headers: Object.fromEntries(
        Array.from({ length: 32 }, (_, i) => ["X-Field-" + i, "ok"]),
      ),
    },
    true,
  ],
  [
    "ExcessHeaders",
    {
      headers: Object.fromEntries(
        Array.from({ length: 33 }, (_, i) => ["X-Field-" + i, "ok"]),
      ),
    },
  ],
  [
    "Bearer",
    {
      secret_headers: {
        Authorization: { secret: "orders", prefix: "Bearer " },
      },
    },
    true,
  ],
  [
    "DynamicSecret",
    {
      secret_headers: {
        Authorization: {
          secret: "${input.name}",
          allowed_secrets: ["orders", "orders-test"],
        },
      },
    },
    true,
  ],
  [
    "UnrestrictedSecret",
    { secret_headers: { Authorization: { secret: "${input.name}" } } },
  ],
  [
    "LiteralWithAllowlist",
    {
      secret_headers: {
        Authorization: { secret: "orders", allowed_secrets: ["orders"] },
      },
    },
  ],
  [
    "Prefix",
    {
      secret_headers: { Authorization: { secret: "orders", prefix: "Token " } },
    },
  ],
  [
    "ConflictingHeaders",
    {
      headers: { "X-Account": "test" },
      secret_headers: { "x-account": { secret: "orders" } },
    },
  ],
  ["Handled", { handled_statuses: [400, 409, 503, 599] }, true],
  ["SuccessStatus", { handled_statuses: [200] }],
  ["UnknownStatus", { handled_statuses: [600] }],
  ["RepeatedStatus", { handled_statuses: [409, 409] }],
  ["RetryAfter", { response_headers: ["Retry-After", "X-Request-Id"] }, true],
  ["Cookie", { response_headers: ["Set-Cookie"] }],
  ["Authorization", { response_headers: ["Authorization"] }],
  ["AllowedBusinessField", { unredacted_keys: ["page_tokens"] }, true],
  ["PasswordField", { unredacted_keys: ["PASSWORD1"] }],
  ["ApiKeyField", { unredacted_keys: ["myAPI_key"] }],
])
  variant(
    "http",
    name,
    { http: { ...nodes.http.http, ...props } },
    !!valid,
    true,
  );

const upload = { connection_id: "reports", extensions: [".pdf"] };
for (const [type, prop] of [
  ["approval", "review_upload"],
  ["callback", "callback_upload"],
]) {
  for (const [key, value, ok] of [
    ["extensions", [".pdf", ".tar.gz"], true],
    ["extensions", []],
    ["extensions", ["pdf"]],
    ["extensions", [".pdf", ".pdf"]],
    ["max_size_bytes", -1],
    ["connection_id", "Bad id"],
    ["folder", "forms", true],
  ]) {
    const suffix = Array.isArray(value)
      ? value.length
        ? value.join("_").replaceAll(".", "ext")
        : "empty"
      : String(value).replaceAll(" ", "").replace("-", "negative");
    variant(
      type,
      "Upload_" + key + "_" + suffix,
      { [prop]: { ...upload, [key]: value } },
      !!ok,
    );
  }
}
for (const [key, values] of Object.entries({
  mode: ["auto", "direct", "proxy", "unknown"],
  expires_seconds: [59, 60, 3600, 3601],
  max_files: [-1, 1, 10, 11],
})) {
  for (const v of values)
    variant(
      "callback",
      "Upload_" + key + "_" + String(v).replace("-", "negative"),
      { callback_upload: { ...upload, [key]: v } },
      !["unknown", 59, 3601, -1, 11].includes(v),
    );
}
const reviewer = { key: "invoice", label: "Invoice", type: "text" };
for (const type of [
  "number",
  "text",
  "multiline",
  "boolean",
  "choice",
  "password",
]) {
  variant(
    "approval",
    "Reviewer_" + type,
    {
      review_fields: [
        {
          ...reviewer,
          type,
          ...(type === "choice" ? { choices: ["ok", "hold"] } : {}),
        },
      ],
    },
    type !== "password",
    true,
  );
}
for (const [name, fields] of Object.entries({
  Duplicate: [reviewer, reviewer],
  MissingKey: [{ label: "Reason", type: "text" }],
  BadKey: [{ ...reviewer, key: "Bad name" }],
  BlankLabel: [{ ...reviewer, label: "" }],
  LongLabel: [{ ...reviewer, label: "a".repeat(121) }],
  NoChoices: [{ ...reviewer, type: "choice" }],
  DuplicateChoices: [{ ...reviewer, type: "choice", choices: ["ok", "ok"] }],
  TooMany: Array.from({ length: 17 }, (_, i) => ({
    ...reviewer,
    key: "item" + i,
  })),
})) {
  variant("approval", "Review_" + name, { review_fields: fields });
}
for (const [name, props, valid] of [
  ["Read", { operation: "read", path: "receipt.pdf" }, true],
  ["Write", { operation: "write", path: "receipt.pdf", content: "SGk=" }, true],
  ["Delete", { operation: "delete", path: "receipt.pdf" }, true],
  [
    "Copy",
    { operation: "write", path: "copy.pdf", source_path: "original.pdf" },
    true,
  ],
  [
    "ConflictingSources",
    {
      operation: "write",
      path: "copy.pdf",
      content: "SGk=",
      source_path: "original.pdf",
    },
  ],
  ["WrongContentType", { operation: "write", path: "copy.pdf", content: 123 }],
  ["NoExtensions", { allowed_extensions: [] }],
  ["NoDot", { allowed_extensions: ["pdf"] }],
  ["Compound", { allowed_extensions: [".tar.gz"] }, true],
  ["BlankPath", { path: "" }],
  ["LongPath", { path: "x".repeat(1025) }],
  ["NegativeSize", { max_size_bytes: -1 }],
  ["Unknown", { operation: "move" }],
  ["InvalidConnection", { connection_id: "bad name" }],
])
  variant("file", name, { file: { ...nodes.file.file, ...props } }, !!valid);

for (const op of [
  "not_equals",
  "contains",
  "greater_than",
  "greater_than_or_equal",
  "less_than",
  "less_than_or_equal",
  "exists",
]) {
  const expr = { ...predicate, operator: op };
  if (op === "exists") delete expr.right;
  variant("condition", "Compare_" + op, { if: expr }, true);
}
for (const [label, attrs, valid] of [
  ["UnknownVersion", { schema_version: "2.0" }],
  ["Child", { kind: "child" }, true],
  ["UnsupportedKind", { kind: "nested" }],
  ["EmptySteps", { steps: [] }],
  ["DuplicateId", { steps: [echo(), echo()] }],
  ["InvalidWorkflowId", { id: "wrong id" }],
  ["NoName", { name: "" }],
  ["TriggerKind", { trigger: { type: "queue" } }],
  ["NegativeVersion", { version: -1 }],
  ["UnknownStep", { steps: [{ id: "bad", type: "future" }] }],
  ["BadStepId", { steps: [echo("Bad name")] }],
  ["EmptyStepId", { steps: [echo("")] }],
  [
    "ReservedActivity",
    { steps: [{ ...echo(), activity: "runloom.internal.file" }] },
  ],
  ["Sequence", { steps: [echo("first"), echo("last")] }, true],
  [
    "HundredSteps",
    { steps: Array.from({ length: 100 }, (_, i) => echo("s" + i)) },
    true,
  ],
  [
    "OverStepLimit",
    { steps: Array.from({ length: 501 }, (_, i) => echo("s" + i)) },
  ],
  [
    "RunMetadata",
    { output: { id: "${run.run_id}", root: "${run.root_workflow_id}" } },
    true,
  ],
  ["NodeReference", { output: "${steps.task.output}" }, true],
  [
    "SignalHandler",
    {
      signal_handlers: [
        {
          id: "handler",
          signal_name: "invoice.updated",
          steps: [echo("update")],
        },
      ],
    },
    true,
  ],
  [
    "DuplicateSignals",
    {
      signal_handlers: ["first", "second"].map((id) => ({
        id,
        signal_name: "invoice.updated",
        steps: [echo(id + "-step")],
      })),
    },
  ],
])
  check("Definition_" + label, { ...draft(echo()), ...attrs }, !!valid);
const subscription = {
  id: "delivery",
  enabled: true,
  destination_id: "wh_test",
  events: ["run.completed"],
};
for (const event of [
  "run.started",
  "run.completed",
  "run.failed",
  "run.cancelled",
  "run.terminated",
  "run.timed_out",
  "run.paused",
  "run.resumed",
  "node.scheduled",
  "node.started",
  "node.completed",
  "node.failed",
  "signal.received",
  "signal.handler_completed",
  "signal.handler_failed",
  "callback.waiting",
  "callback.received",
  "child.completed",
  "child.failed",
]) {
  check(
    "Subscription_" + event.replace(".", "_"),
    { ...draft(echo()), webhooks: [{ ...subscription, events: [event] }] },
    true,
    "webhooks",
  );
}
for (const [name, changes, ok] of [
  ["Draft", { include_draft_runs: true }, true],
  ["Children", { scope: "children" }, true],
  ["Tree", { scope: "tree" }, true],
  ["Unknown", { events: ["unknown"] }],
  ["Empty", { events: [] }],
  ["Duplicate", { events: ["run.failed", "run.failed"] }],
  ["BadScope", { scope: "parent" }],
  ["BadDestination", { destination_id: "invalid" }],
]) {
  check(
    "Subscription_" + name,
    { ...draft(echo()), webhooks: [{ ...subscription, ...changes }] },
    !!ok,
    "webhooks",
  );
}

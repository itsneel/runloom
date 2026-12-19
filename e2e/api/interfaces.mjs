import { nodes, runtime } from "./nodes.mjs";
export const interfaces = [];
// Endpoint-level authorization tests never send valid mutation bodies.
const surfaces = {
  workflows: [
    "GET definitions",
    "GET definitions/fixture",
    "GET definitions/fixture/history",
    "GET definitions/fixture/node-attribution",
    "POST definitions/fixture/publish",
    "POST definitions/fixture/retire",
    "POST definitions/fixture/test",
    "POST definitions/validate",
    "GET runs",
    "GET run-counts",
    "POST runs",
    "GET runs/fixture",
    "GET runs/fixture/history",
    "POST runs/fixture/terminate",
    "POST runs/fixture/cancel",
    "POST runs/fixture/resume",
  ],
  reviews: ["POST runs/fixture/approvals"],
  signals: ["POST runs/fixture/signals/test"],
  files: ["GET runs/fixture/files.zip"],
  schedules: [
    "GET schedules",
    "POST schedules",
    "GET schedules/fixture",
    "DELETE schedules/fixture",
    "POST schedules/fixture/pause",
  ],
  management: [
    "GET projects",
    "POST projects",
    "GET environment",
    "PUT environment/TEST",
    "GET audit",
    "GET prompts",
    "POST variables",
  ],
  mcp: [
    "GET mcp/access/status",
    "GET mcp/access/connections",
    "POST mcp/access/connections",
  ],
  webhooks: [
    "GET webhook-destinations",
    "POST webhook-destinations",
    "GET webhook-deliveries",
  ],
  "workflow-builder": [
    "GET catalog",
    "POST code/test",
    "POST definitions",
    "GET authoring/workflows",
  ],
};
for (const [module, routes] of Object.entries(surfaces))
  for (const route of routes) {
    const [method, path] = route.split(" ");
    const id = method + "_" + path.replace(/[^a-z]+/g, "_");
    interfaces.push({
      name: "LoginRequired_" + id,
      kind: "anonymous",
      method,
      path: "/api/v1/studio/" + path,
      status: 401,
      group: "auth",
    });
    if (
      method === "GET" &&
      !["catalog", "mcp/access/status", "mcp/access/connections"].includes(path)
    ) {
      interfaces.push({
        name: "ForeignTeam_" + id,
        kind: "foreign",
        method,
        path: "/api/v1/studio/" + path,
        status: 403,
        group: module,
        quick: true,
      });
    }
  }
for (const route of [
  "GET workflows",
  "GET workflows/fixture",
  "POST runs",
  "GET runs/fixture",
  "POST runs/fixture/cancel",
  "POST runs/fixture/signals/ready",
  "POST runs/fixture/callbacks/callback",
  "POST runs/fixture/callbacks/callback/uploads",
  "PUT runs/fixture/callbacks/callback/uploads/document",
]) {
  const [method, path] = route.split(" ");
  for (const kind of ["anonymous", "studio"]) {
    interfaces.push({
      name: "Consumer_" + kind + "_" + method + "_" + path.replaceAll("/", "_"),
      kind,
      path: "/api/v1/" + path,
      method,
      group: "consumer",
      status: 401,
    });
  }
}
for (const path of [
  "secrets",
  "connections",
  "storage-connections",
  "service-accounts",
  "members",
]) {
  interfaces.push({
    name: "TeamOnly_" + path.replaceAll("-", "_"),
    kind: "team",
    path,
    group: "management",
    method: "GET",
    status: 401,
  });
}
for (const type of Object.keys(nodes))
  interfaces.push({
    name: "McpContract_" + type,
    kind: "node",
    path: type,
    group: "mcp",
    quick: ["approval", "http", "callback"].includes(type),
  });
for (const tool of [
  "list_node_types",
  "list_projects",
  "list_review_groups",
  "list_workflows",
  "get_workflow_contract",
  "list_storage_connections",
])
  interfaces.push({
    name: "McpDiscovery_" + tool,
    kind: "tool",
    path: tool,
    group: "mcp",
  });
for (const [name, value] of Object.entries({
  EmptyString: "",
  Multilingual: "नमस्ते 世界",
  Emoji: "🚀",
  Multiline: "a\nb",
  Tabs: "a\tb",
  EmbeddedQuotes: '"sum"',
  Backslash: "docs\\test",
  False: false,
  True: true,
  Zero: 0,
  Negative: -53,
  Fraction: 0.125,
  EmptyObject: {},
  Nested: { item: { count: 1 } },
  Array: [1, 2],
  MixedArray: ["1", false, 0],
  ObjectList: [{ code: 1 }, { code: 2 }],
  EmptyList: [],
  Url: "https://example.org/?a=1&b=2",
  Date: "2026-09-30T06:00:00Z",
  TemplateLiteral: "${input.literal}",
  NumericText: "00017",
})) {
  interfaces.push({
    name: "VariableRoundTrip_" + name,
    kind: "variable",
    body: { value },
    group: "management",
  });
}
for (const [name, expr, want] of [
  ["Sum", "input.values.reduce((a,b)=>a+b,0)", 12],
  ["Product", "input.values.reduce((a,b)=>a*b,1)", 60],
  ["Descending", "input.values.sort((a,b)=>b-a)", [5, 4, 3]],
  ["Range", "input.values.filter(v=>v>=4)", [4, 5]],
  ["Map", "input.values.map(v=>v*2)", [6, 8, 10]],
  ["Nested", "({user:{id:input.key}})", { user: { id: "A" } }],
  ["Boolean", "input.values.every(n=>n>0)", true],
  ["Unicode", "'שלום'", "שלום"],
  ["Empty", "[]", []],
  ["Fallback", "input.missing??0", 0],
  ["Decimal", "Math.round(1234.5)/100", 12.35],
  ["Join", "input.values.join('-')", "3-4-5"],
  ["Stringify", "JSON.stringify(input.values)", "[3,4,5]"],
  ["Optional", "input.order?.id??false", false],
]) {
  interfaces.push({
    name: "Code_" + name,
    group: "workflow-builder",
    kind: "code",
    body: {
      code: { runtime, source: "return {value:" + expr + "};" },
      input: { values: [3, 4, 5], key: "A" },
    },
    want: { value: want },
    status: 200,
  });
}
for (const [name, body] of Object.entries({
  NoSource: { code: { runtime } },
  NoRuntime: { code: { source: "return {}" } },
  WrongRuntime: { code: { runtime: "browser", source: "return {}" } },
  BadInput: { code: { runtime, source: "return {}" }, input: [1] },
  Syntax: { code: { runtime, source: "return {" } },
  Thrown: { code: { runtime, source: "throw new Error('invalid')" } },
  UnknownField: { code: { runtime, source: "return {}" }, extra: true },
})) {
  interfaces.push({
    name: "CodeReject_" + name,
    kind: "code",
    group: "workflow-builder",
    body,
    status: 422,
  });
}

// Always create paused schedules against a synthetic published workflow.
// The calendar inputs are absolute future dates, independent of the runner time zone.
const future = "2090-05-12T14:30:00Z";
for (const [name, body, valid] of [
  ["EveryMinute", { interval_seconds: 60 }, true],
  ["YearlyInterval", { interval_seconds: 31536000 }, true],
  ["WeekdaysIndia", { cron: "0 9 * * 1-5", time_zone: "Asia/Kolkata" }, true],
  [
    "SundaysNewYork",
    { cron: "0 10 * * 0", time_zone: "America/New_York" },
    true,
  ],
  ["UtcOnce", { at: future }, true],
  ["OffsetOnce", { at: "2090-05-12T20:00:00+05:30" }, true],
  ["ShortInterval", { interval_seconds: 59 }],
  ["LongInterval", { interval_seconds: 31536001 }],
  ["NegativeInterval", { interval_seconds: -60 }],
  ["NoFrequency", {}],
  ["IntervalAndCron", { interval_seconds: 60, cron: "0 9 * * *" }],
  ["IntervalAndDate", { interval_seconds: 60, at: future }],
  ["DateAndCron", { cron: "0 9 * * *", at: future }],
  ["UnknownZone", { cron: "0 9 * * *", time_zone: "Not/A_Zone" }],
  ["MissingZoneOffset", { at: "2090-05-12T14:30:00" }],
  ["InvalidDate", { at: "2090-02-30T14:30:00Z" }],
  ["PastDate", { at: "2000-01-01T00:00:00Z" }],
  ["CronHasSeconds", { cron: "0 0 9 * * *" }],
  ["CronTooShort", { cron: "0 9 * *" }],
  ["Unnamed", { interval_seconds: 60, name: "  " }],
  ["NameTooLong", { interval_seconds: 60, name: "x".repeat(121) }],
  ["DraftVersion", { interval_seconds: 60, version: 0 }],
  ["NegativeVersion", { interval_seconds: 60, version: -1 }],
]) {
  interfaces.push({
    name: "Calendar_" + name,
    kind: "schedule",
    group: "schedules",
    body,
    status: valid ? 201 : 422,
  });
}

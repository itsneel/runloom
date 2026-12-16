export interface Visit {
  workflow: string;
  run: string;
  definition: string;
  task: string;
  group: string;
  reviewer?: string;
  opened: string;
  first_claim?: string;
  due?: string;
  ended?: string;
  outcome?: string;
  draft?: boolean;
  test?: boolean;
  overdue?: boolean;
  on_time?: boolean;
  resolution_ms?: number;
  queue_ms?: number;
}

export const outcomes: Record<string, string> = {
  approve: "Approved",
  reject: "Rejected",
  confirm: "Confirmed",
  submit: "Submitted",
  submit_file: "File submitted",
  escalate: "Escalated",
  timeout: "Timed out",
  cancel: "Cancelled",
  closed: "Run closed",
};

export function resolved(row: Visit) {
  return ["approve", "reject", "confirm", "submit", "submit_file"].includes(
    row.outcome || "",
  );
}

export function daysBack(now: number, n: number) {
  const offset = 330 * 60_000;
  const day = 86_400_000;
  return (Math.floor((now + offset) / day) - n) * day - offset;
}

export function describeTime(ms: number | null) {
  if (ms === null || !Number.isFinite(ms)) return "—";
  const secs = Math.max(0, Math.round(ms / 1000));
  if (secs < 60) return secs + "s";
  if (secs < 3600) return Math.floor(secs / 60) + "m " + (secs % 60) + "s";
  return Math.floor(secs / 3600) + "h " + Math.floor((secs % 3600) / 60) + "m";
}

export function summarize(rows: Visit[]) {
  const open = rows.filter((r) => !r.outcome);
  const done = rows.filter(resolved);
  const due = done.filter((r) => r.on_time !== undefined);
  const onTime = due.filter((r) => r.on_time).length;
  const average = (times: number[]) =>
    times.length ? times.reduce((a, b) => a + b, 0) / times.length : null;
  return {
    open: open.length,
    unassigned: open.filter((r) => !r.reviewer).length,
    drafts: open.filter((r) => r.draft).length,
    overdue: open.filter((r) => r.overdue).length,
    completed: done.length,
    onTime,
    deadlines: due.length,
    sla: due.length ? Math.round((onTime * 100) / due.length) + "%" : "—",
    resolution: describeTime(
      average(done.flatMap((r) => r.resolution_ms ?? [])),
    ),
    queue: describeTime(average(done.flatMap((r) => r.queue_ms ?? []))),
    escalated: rows.filter((r) => r.outcome === "escalate").length,
  };
}

export function exportCSV(rows: Visit[], cutoff: number, generated: string) {
  const cell = (value: string | undefined) => {
    let text = value || "";
    if (/^\s*[=+@-]|^[\t\r\n]/.test(text)) text = "'" + text;
    return '"' + text.replaceAll('"', '""') + '"';
  };
  return [
    [
      "Workflow",
      "Run",
      "Task",
      "Group",
      "Reviewer",
      "Received",
      "First claim",
      "Due",
      "Closed",
      "Outcome",
      "Test",
      "Report cutoff (UTC)",
      "Calculated (UTC)",
    ],
    ...rows.map((r) => [
      r.definition,
      r.run,
      r.task,
      r.group,
      r.reviewer,
      r.opened,
      r.first_claim,
      r.due,
      r.ended,
      r.outcome || "open",
      r.test ? "Yes" : "No",
      new Date(cutoff).toISOString(),
      generated,
    ]),
  ]
    .map((row) => row.map(cell).join(","))
    .join("\r\n");
}

import {
  Component,
  computed,
  effect,
  input,
  output,
  signal,
  untracked,
} from "@angular/core";
import { DatePipe } from "@angular/common";
import { ReviewSession } from "./review-session";
import {
  daysBack,
  describeTime,
  exportCSV,
  outcomes,
  resolved,
  summarize,
  type Visit,
} from "./review-metrics";

interface Page {
  rows: Visit[];
  next: number;
  partial: boolean;
  as_of: string;
  ready: boolean;
  generated_at: string;
  stale: boolean;
}

@Component({
  selector: "rl-review-report",
  imports: [DatePipe],
  templateUrl: "./review-report.html",
  styleUrl: "./review-report.scss",
})
export class ReviewReport {
  readonly session = input.required<ReviewSession>();
  readonly group = input.required<string>();
  readonly team = input.required<string>();
  readonly inspect = output<Visit>();
  readonly busy = signal(false);
  readonly error = signal("");
  readonly next = signal(0);
  readonly partial = signal(false);
  readonly visits = signal<Visit[]>([]);
  readonly now = signal(Date.now());
  readonly days = signal(7);
  readonly includeTests = signal(false);
  readonly workflow = signal("");
  readonly page = signal(0);
  readonly outcomes = outcomes;
  readonly generated = signal("");
  readonly stale = signal(false);
  private generation = 0;

  constructor() {
    effect((onCleanup) => {
      this.team();
      this.group();
      onCleanup(() => this.generation++);
      untracked(() => {
        this.workflow.set("");
        this.includeTests.set(false);
        void this.load();
      });
    });
  }

  async load(offset = 0) {
    const id = ++this.generation;
    this.busy.set(true);
    this.error.set("");
    if (!offset) {
      this.generated.set("");
      this.visits.set([]);
      this.next.set(0);
      this.partial.set(false);
      this.page.set(0);
    }
    const seen = new Map(
      (offset ? this.visits() : []).map((row) => [
        JSON.stringify([row.run, row.task, row.group]),
        row,
      ]),
    );
    let partial = offset > 0 && this.partial();
    try {
      // Bound each refresh. Older history can be requested explicitly.
      for (let i = 0; i < 10; i++) {
        const data = await this.session().call<Page>(
          "teams/" +
            encodeURIComponent(this.team()) +
            "/reports?scope=mine&offset=" +
            offset,
        );
        if (id !== this.generation) return;
        if (!data.ready) return;
        if (this.generated() && this.generated() !== data.generated_at) {
          throw new Error("A newer report is available. Refresh to load it.");
        }
        this.generated.set(data.generated_at);
        this.stale.set(data.stale);
        for (const row of data.rows)
          seen.set(JSON.stringify([row.run, row.task, row.group]), row);
        partial ||= data.partial;
        this.now.set(Date.parse(data.as_of));
        offset = data.next;
        if (!offset) break;
      }
      this.next.set(offset);
      this.partial.set(partial);
      this.visits.set([...seen.values()]);
    } catch (e) {
      if (id === this.generation) {
        this.visits.set([]);
        this.next.set(0);
        this.error.set(
          e instanceof Error ? e.message : "Could not load report.",
        );
      }
    } finally {
      if (id === this.generation) this.busy.set(false);
    }
  }

  readonly available = computed(() =>
    this.visits().filter((r) => this.includeTests() || !r.test),
  );
  readonly workflows = computed(() =>
    [...new Set(this.available().map((r) => r.definition))].sort(),
  );
  readonly selected = computed(() =>
    this.available().filter(
      (r) => !this.workflow() || r.definition === this.workflow(),
    ),
  );
  readonly rows = computed(() => {
    const start = daysBack(this.now(), this.days() - 1);
    return this.selected()
      .filter((r) => !r.outcome || (!!r.ended && Date.parse(r.ended) >= start))
      .sort(
        (a, b) =>
          Date.parse(b.ended || b.opened) - Date.parse(a.ended || a.opened),
      );
  });
  readonly stats = computed(() => summarize(this.rows()));
  readonly daily = computed(() => {
    const days = Array.from({ length: this.days() }, (_, i) => ({
      at: daysBack(this.now(), this.days() - 1 - i),
      count: 0,
    }));
    const index = new Map(days.map((d) => [d.at, d]));
    for (const r of this.rows()) {
      if (!resolved(r)) continue;
      const day = index.get(daysBack(Date.parse(r.ended!), 0));
      if (day) day.count++;
    }
    const peak = Math.max(1, ...days.map((d) => d.count));
    return days.map((d) => ({ ...d, percent: (d.count * 100) / peak }));
  });
  readonly breakdown = computed(() => {
    const counts = new Map<string, number>();
    for (const row of this.rows())
      if (row.outcome)
        counts.set(row.outcome, (counts.get(row.outcome) || 0) + 1);
    return [...counts].sort((a, b) => b[1] - a[1]);
  });
  readonly recent = computed(() =>
    this.rows().slice(this.page() * 10, this.page() * 10 + 10),
  );
  elapsed(r: Visit) {
    return describeTime(r.resolution_ms ?? null);
  }
  export() {
    const link = document.createElement("a");
    link.href = URL.createObjectURL(
      new Blob([exportCSV(this.rows(), this.now(), this.generated())], {
        type: "text/csv;charset=utf-8",
      }),
    );
    link.download = "review-report.csv";
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  }
}

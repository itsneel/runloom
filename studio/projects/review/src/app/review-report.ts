import { Component, computed, effect, input, output, signal, untracked } from '@angular/core';
import { DatePipe } from '@angular/common';
import { ReviewSession } from './review-session';
import {
  daysBack,
  describeTime,
  exportCSV,
  outcomes,
  resolved,
  summarize,
  type Visit,
} from './review-metrics';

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
  selector: 'rl-review-report',
  imports: [DatePipe],
  templateUrl: './review-report.html',
  styleUrl: './review-report.scss',
})
export class ReviewReport {
  public readonly session = input.required<ReviewSession>();
  public readonly group = input.required<string>();
  public readonly team = input.required<string>();
  public readonly scope = input.required<'mine' | 'team'>();
  public readonly reviewer = signal('');
  public readonly filterGroup = signal('');
  public readonly dimension = signal<'reviewer' | 'group' | 'definition' | 'task'>('reviewer');
  public readonly inspect = output<Visit>();
  public readonly busy = signal(false);
  public readonly error = signal('');
  public readonly next = signal(0);
  public readonly partial = signal(false);
  public readonly visits = signal<Visit[]>([]);
  public readonly now = signal(Date.now());
  public readonly days = signal(7);
  public readonly includeTests = signal(false);
  public readonly workflow = signal('');
  public readonly page = signal(0);
  public readonly outcomes = outcomes;
  public readonly generated = signal('');
  public readonly stale = signal(false);
  private generation = 0;

  public constructor() {
    effect((onCleanup) => {
      this.team();
      this.group();
      this.scope();
      onCleanup(() => this.generation++);
      untracked(() => {
        this.workflow.set('');
        this.reviewer.set('');
        this.filterGroup.set('');
        this.includeTests.set(false);
        void this.load();
      });
    });
  }

  public async load(offset = 0) {
    const id = ++this.generation;
    this.busy.set(true);
    this.error.set('');
    if (!offset) {
      this.generated.set('');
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
          'teams/' +
            encodeURIComponent(this.team()) +
            '/reports?scope=' +
            this.scope() +
            '&offset=' +
            offset,
        );
        if (id !== this.generation) return;
        if (!data.ready) return;
        if (this.generated() && this.generated() !== data.generated_at) {
          throw new Error('A newer report is available. Refresh to load it.');
        }
        this.generated.set(data.generated_at);
        this.stale.set(data.stale);
        for (const row of data.rows) seen.set(JSON.stringify([row.run, row.task, row.group]), row);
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
        this.error.set(e instanceof Error ? e.message : 'Could not load report.');
      }
    } finally {
      if (id === this.generation) this.busy.set(false);
    }
  }

  public readonly available = computed(() =>
    this.visits().filter((r) => this.includeTests() || !r.test),
  );
  public readonly workflows = computed(() =>
    [...new Set(this.available().map((r) => r.definition))].sort(),
  );
  public readonly groups = computed(() =>
    [...new Set(this.available().map((r) => r.group))].sort(),
  );
  public readonly reviewers = computed(() =>
    [...new Set(this.available().map((r) => r.reviewer || 'Unassigned'))].sort(),
  );
  public readonly selected = computed(() =>
    this.available().filter(
      (r) =>
        (!this.workflow() || r.definition === this.workflow()) &&
        (!this.filterGroup() || r.group === this.filterGroup()) &&
        (!this.reviewer() || (r.reviewer || 'Unassigned') === this.reviewer()),
    ),
  );
  public readonly rows = computed(() => {
    const start = daysBack(this.now(), this.days() - 1);
    return this.selected()
      .filter((r) => !r.outcome || (!!r.ended && Date.parse(r.ended) >= start))
      .sort((a, b) => Date.parse(b.ended || b.opened) - Date.parse(a.ended || a.opened));
  });
  public readonly workload = computed(() => {
    const groups = new Map<string, Visit[]>();
    for (const row of this.rows()) {
      const key =
        this.dimension() === 'task'
          ? row.definition + ' / ' + row.task.split(':')[0]
          : row[this.dimension()] || 'Unassigned';
      const list = groups.get(key) || [];
      list.push(row);
      groups.set(key, list);
    }
    return [...groups]
      .map(([name, rows]) => ({ name, ...summarize(rows) }))
      .sort((a, b) => b.overdue - a.overdue || b.open - a.open || a.name.localeCompare(b.name));
  });
  public readonly aging = computed(() => {
    const result = [
      { name: 'Under 1 day', count: 0 },
      { name: '1–3 days', count: 0 },
      { name: '3–7 days', count: 0 },
      { name: '7+ days', count: 0 },
    ];
    for (const row of this.rows())
      if (!row.outcome) {
        const days = (this.now() - Date.parse(row.opened)) / 86400000;
        result[days < 1 ? 0 : days < 3 ? 1 : days < 7 ? 2 : 3].count++;
      }
    return result;
  });
  public readonly stats = computed(() => summarize(this.rows()));
  public readonly daily = computed(() => {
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
  public readonly breakdown = computed(() => {
    const counts = new Map<string, number>();
    for (const row of this.rows())
      if (row.outcome) counts.set(row.outcome, (counts.get(row.outcome) || 0) + 1);
    return [...counts].sort((a, b) => b[1] - a[1]);
  });
  public readonly recent = computed(() =>
    this.rows().slice(this.page() * 10, this.page() * 10 + 10),
  );

  public elapsed(r: Visit) {
    return describeTime(r.resolution_ms ?? null);
  }

  public export() {
    const link = document.createElement('a');
    link.href = URL.createObjectURL(
      new Blob([exportCSV(this.rows(), this.now(), this.generated())], {
        type: 'text/csv;charset=utf-8',
      }),
    );
    link.download = 'review-report.csv';
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  }
}

import { signal } from '@angular/core';
import type {
  PlatformApi,
  SystemSchedule,
  SystemSchedules,
  SystemHistory,
} from '../services/platform-api';

export class SystemWorkflowsState {
  readonly schedules = signal<SystemSchedules | undefined>(undefined);
  readonly selected = signal<SystemSchedule | undefined>(undefined);
  readonly history = signal<SystemHistory | undefined>(undefined);
  readonly error = signal('');
  readonly busy = signal(false);
  readonly page = signal(0);
  readonly window = signal('1h');
  setWindow(value: string): void {
    this.window.set(value);
    const current = this.selected();
    if (current) void this.show(current);
  }
  private cursors: (string | undefined)[] = [undefined];
  private generation = 0;

  constructor(private readonly api: Pick<PlatformApi, 'systemSchedules' | 'systemRuns'>) {}

  async refresh(offset = this.schedules()?.offset ?? 0): Promise<void> {
    const generation = ++this.generation;
    const current = this.selected()?.id;
    this.busy.set(true);
    this.error.set('');
    this.history.set(undefined);
    try {
      const schedules = await this.api.systemSchedules(offset);
      if (generation !== this.generation) return;
      this.schedules.set(schedules);
      const chosen = schedules.items.find((s) => s.id === current) ?? schedules.items[0];
      this.selected.set(chosen);
      if (chosen) await this.show(chosen);
    } catch {
      if (generation === this.generation)
        this.failure('Could not load schedules. Check your platform access and try again.');
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }

  async show(schedule: SystemSchedule, page = 0): Promise<void> {
    const generation = ++this.generation;
    if (page === 0) this.cursors = [undefined];
    this.selected.set(schedule);
    this.page.set(page);
    this.busy.set(true);
    this.error.set('');
    this.history.set(undefined);
    try {
      const result = await this.api.systemRuns(schedule.team_id, this.window(), this.cursors[page]);
      if (generation !== this.generation) return;
      this.history.set(result);
      this.cursors[page + 1] = result.next_before;
    } catch {
      if (generation === this.generation)
        this.failure('Could not load run history. Refresh to check the schedule and your access.');
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }
  destroy(): void {
    this.generation++;
  }
  private failure(message: string) {
    this.schedules.set(undefined);
    this.selected.set(undefined);
    this.history.set(undefined);
    this.error.set(message);
  }
}

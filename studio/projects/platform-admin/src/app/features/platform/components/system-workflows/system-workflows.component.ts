import { DatePipe } from '@angular/common';
import { Component, DestroyRef, ElementRef, ViewChild, inject, signal } from '@angular/core';
import { UiIcon } from '@runloom/studio-platform';
import { PlatformApi, SystemRun, SystemSchedule } from '../../services/platform-api';
import { SystemWorkflowsState } from '../../state/system-workflows';

@Component({
  selector: 'runloom-system-workflows',
  imports: [DatePipe, UiIcon],
  templateUrl: './system-workflows.component.html',
  styleUrl: './system-workflows.component.scss',
})
export class SystemWorkflows {
  readonly state = new SystemWorkflowsState(inject(PlatformApi));
  @ViewChild('historyTitle') title?: ElementRef<HTMLElement>;
  readonly expanded = signal('');
  readonly min = Math.min;
  readonly errors: Record<string, string> = {
    sweep_failed: 'The reconciliation activity failed.',
    sweep_timed_out: 'The reconciliation activity timed out.',
    workflow_failed: 'The workflow failed.',
    workflow_timed_out: 'The workflow timed out.',
  };
  constructor() {
    inject(DestroyRef).onDestroy(() => this.state.destroy());
    void this.state.refresh();
  }
  select(schedule: SystemSchedule, page = 0): void {
    void this.state.show(schedule, page);
    this.title?.nativeElement.focus();
  }
  interval(seconds: number): string {
    if (!seconds) return 'Custom';
    if (seconds % 3600 === 0)
      return seconds === 3600 ? 'Hourly' : 'Every ' + seconds / 3600 + ' hours';
    if (seconds % 60 === 0)
      return seconds === 60 ? 'Every minute' : 'Every ' + seconds / 60 + ' minutes';
    return seconds === 1 ? 'Every second' : 'Every ' + seconds + ' seconds';
  }
  status(value?: string): string {
    return value ? value.replaceAll('_', ' ') : 'No runs';
  }
  duration(run: SystemRun): string {
    if (!run.closed_at) return run.status === 'running' ? 'In progress' : '—';
    const ms = Math.max(0, Date.parse(run.closed_at) - Date.parse(run.started_at));
    if (ms < 1000) return ms + ' ms';
    if (ms < 60000) return (ms / 1000).toFixed(1) + ' s';
    return Math.floor(ms / 60000) + 'm ' + Math.floor((ms % 60000) / 1000) + 's';
  }
}

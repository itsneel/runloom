import { DatePipe } from '@angular/common';
import { Component, computed, input, linkedSignal, OnDestroy, output, signal } from '@angular/core';
import { UiIcon } from '@runloom/studio-platform';
import type { CompletedTask, Task } from './review-desk';

export interface BoardItem {
  task: Task;
  lane: 'Available' | 'Mine' | 'With others';
  reminded: boolean;
  overdue: boolean;
}

@Component({
  selector: 'rl-review-board',
  imports: [DatePipe, UiIcon],
  templateUrl: './review-board.html',
  styleUrl: './review-board.scss',
})
export class ReviewBoard implements OnDestroy {
  public readonly items = input.required<BoardItem[]>();
  public readonly decisions = input.required<CompletedTask[]>();
  public readonly outcome = input.required<Record<string, string>>();
  public readonly group = input.required<string>();
  public readonly next = input.required<number>();
  public readonly busy = input.required<boolean>();
  public readonly openTask = output<Task>();
  public readonly openHistory = output<CompletedTask>();
  public readonly claim = output<Task>();
  public readonly dragging = output<boolean>();
  public readonly more = output<void>();

  public readonly query = linkedSignal({ source: this.group, computation: () => '' });
  public readonly dragged = signal<Task | undefined>(undefined);
  public readonly lanes = computed(() => {
    const names = ['Available', 'Mine', 'With others'] as const;
    return names.map((name) => ({
      name,
      cards: this.items().filter((item) => item.lane === name && this.matches(item.task)),
    }));
  });
  public readonly completed = computed(() => {
    // The open queue and history are separate snapshots.
    const open = new Set(this.items().map(({ task }) => task.run + ':' + task.task_id));
    return this.decisions().filter(
      (row) => !open.has(row.run + ':' + row.task) && this.matches(row),
    );
  });

  private matches(row: Task | CompletedTask) {
    const query = this.query().trim().toLowerCase();
    return (
      !query ||
      [
        row.definition,
        row.workflow,
        row.run,
        ...(row.tags || []),
        ...('prompt' in row ? [row.prompt] : [row.actor, this.outcome()[row.operation]]),
      ].some((value) => value?.toLowerCase().includes(query))
    );
  }

  public start(event: DragEvent, item: BoardItem) {
    if (item.lane !== 'Available' || this.busy() || !event.dataTransfer) {
      event.preventDefault();
      return;
    }
    event.dataTransfer.effectAllowed = 'move';
    event.dataTransfer.setData('text/plain', 'Review task');
    this.dragged.set(item.task);
    this.dragging.emit(true);
  }

  public allowDrop(event: DragEvent, lane: string) {
    if (lane === 'Mine' && this.dragged() && !this.busy()) {
      event.preventDefault();
      if (event.dataTransfer) event.dataTransfer.dropEffect = 'move';
    }
  }

  public drop(event: DragEvent, lane: string) {
    event.preventDefault();
    const task = this.dragged();
    this.endDrag();
    if (
      lane === 'Mine' &&
      task &&
      !this.busy() &&
      this.items().some((item) => item.task === task && item.lane === 'Available')
    ) {
      this.claim.emit(task);
    }
  }

  public endDrag() {
    if (!this.dragged()) return;
    this.dragged.set(undefined);
    this.dragging.emit(false);
  }

  public ngOnDestroy() {
    this.endDrag();
  }
}

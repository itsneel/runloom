import { DatePipe } from "@angular/common";
import {
  Component,
  computed,
  input,
  linkedSignal,
  OnDestroy,
  output,
  signal,
} from "@angular/core";
import { UiIcon } from "@runloom/studio-platform";
import type { CompletedTask, Task } from "./review-desk";

export interface BoardItem {
  task: Task;
  lane: "Available" | "Mine" | "With others";
  reminded: boolean;
  overdue: boolean;
}

@Component({
  selector: "rl-review-board",
  imports: [DatePipe, UiIcon],
  templateUrl: "./review-board.html",
  styleUrl: "./review-board.scss",
})
export class ReviewBoard implements OnDestroy {
  readonly items = input.required<BoardItem[]>();
  readonly decisions = input.required<CompletedTask[]>();
  readonly outcome = input.required<Record<string, string>>();
  readonly group = input.required<string>();
  readonly next = input.required<number>();
  readonly busy = input.required<boolean>();
  readonly openTask = output<Task>();
  readonly openHistory = output<CompletedTask>();
  readonly claim = output<Task>();
  readonly dragging = output<boolean>();
  readonly more = output<void>();

  readonly query = linkedSignal({ source: this.group, computation: () => "" });
  readonly dragged = signal<Task | undefined>(undefined);
  readonly lanes = computed(() => {
    const names = ["Available", "Mine", "With others"] as const;
    return names.map((name) => ({
      name,
      cards: this.items().filter(
        (item) => item.lane === name && this.matches(item.task),
      ),
    }));
  });
  readonly completed = computed(() => {
    // The open queue and history are separate snapshots.
    const open = new Set(
      this.items().map(({ task }) => task.run + ":" + task.task_id),
    );
    return this.decisions().filter(
      (row) => !open.has(row.run + ":" + row.task) && this.matches(row),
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
        ...("prompt" in row
          ? [row.prompt]
          : [row.actor, this.outcome()[row.operation]]),
      ].some((value) => value?.toLowerCase().includes(query))
    );
  }

  start(event: DragEvent, item: BoardItem) {
    if (item.lane !== "Available" || this.busy() || !event.dataTransfer) {
      event.preventDefault();
      return;
    }
    event.dataTransfer.effectAllowed = "move";
    event.dataTransfer.setData("text/plain", "Review task");
    this.dragged.set(item.task);
    this.dragging.emit(true);
  }

  allowDrop(event: DragEvent, lane: string) {
    if (lane === "Mine" && this.dragged() && !this.busy()) {
      event.preventDefault();
      if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
    }
  }

  drop(event: DragEvent, lane: string) {
    event.preventDefault();
    const task = this.dragged();
    this.endDrag();
    if (
      lane === "Mine" &&
      task &&
      !this.busy() &&
      this.items().some(
        (item) => item.task === task && item.lane === "Available",
      )
    ) {
      this.claim.emit(task);
    }
  }

  endDrag() {
    if (!this.dragged()) return;
    this.dragged.set(undefined);
    this.dragging.emit(false);
  }

  ngOnDestroy() {
    this.endDrag();
  }
}

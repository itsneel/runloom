import { CommonModule } from '@angular/common';
import { Component, EventEmitter, Input, OnChanges, Output } from '@angular/core';
import type { RunRecord } from '../../models/run.models';
import { runForest, type RunBranch } from '../../utils/run-tree';
import { runStatus, durationLabel, runTone } from '../../utils/run-history.utils';

@Component({
  selector: 'runloom-run-tree',
  imports: [CommonModule],
  templateUrl: './run-tree.component.html',
  styleUrl: './run-tree.component.scss',
})
export class RunTree implements OnChanges {
  @Input({ required: true }) runs: RunRecord[] = [];
  @Input() current = '';
  @Output() openRun = new EventEmitter<string>();
  @Output() selectTag = new EventEmitter<string>();

  roots: RunBranch[] = [];
  readonly collapsed = new Set<string>();
  readonly status = runStatus;
  readonly duration = durationLabel;
  readonly tone = runTone;

  ngOnChanges(): void {
    this.roots = runForest(this.runs, !!this.current);
  }

  toggle(id: string): void {
    if (!this.collapsed.delete(id)) this.collapsed.add(id);
  }
}

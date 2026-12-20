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
  @Input({ required: true }) public runs: RunRecord[] = [];
  @Input() public current = '';
  @Output() public openRun = new EventEmitter<string>();
  @Output() public selectTag = new EventEmitter<string>();

  public roots: RunBranch[] = [];
  public readonly collapsed = new Set<string>();
  public readonly status = runStatus;
  public readonly duration = durationLabel;
  public readonly tone = runTone;

  public ngOnChanges(): void {
    this.roots = runForest(this.runs, !!this.current);
  }

  public toggle(id: string): void {
    if (!this.collapsed.delete(id)) this.collapsed.add(id);
  }
}

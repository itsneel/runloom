import { DatePipe } from '@angular/common';
import { Component, EventEmitter, Input, OnChanges, Output } from '@angular/core';
import type { DefinitionCommit, DefinitionHistory } from '../../../core/models/workflow.types';

@Component({
  selector: 'runloom-publish-history',
  imports: [DatePipe],
  templateUrl: './publish-history.component.html',
  styleUrl: './publish-history.component.scss',
})
export class PublishHistoryComponent implements OnChanges {
  @Input({ required: true }) public history!: DefinitionHistory;
  @Input() public inDialog = false;
  @Output() public inspectVersion = new EventEmitter<number>();
  public releases: { version: number; retired: boolean; commit?: DefinitionCommit }[] = [];

  public ngOnChanges(): void {
    const commits = new Map<number, DefinitionCommit>();
    for (const commit of [...(this.history.commits ?? []), ...(this.history.publishes ?? [])]) {
      if (commit.kind === 'publish' && commit.published_version)
        commits.set(commit.published_version, commit);
    }
    this.releases = [...(this.history.published_versions ?? [])]
      .sort((a, b) => b - a)
      .map((version) => ({
        version,
        retired: !!this.history.retired,
        commit: commits.get(version),
      }));
  }
}

import { Component, input, OnChanges, output, signal, SimpleChanges } from '@angular/core';
import type { ReviewSession } from './review-session';

interface GroupRow {
  id: string;
  name: string;
  reviewers: number;
  managers: number;
}

@Component({
  selector: 'rl-review-group-table',
  templateUrl: './review-group-table.html',
  styleUrl: './review-group-table.scss',
})
export class ReviewGroupTable implements OnChanges {
  public readonly groups = input.required<GroupRow[]>();
  public readonly team = input.required<string>();
  public readonly session = input.required<ReviewSession>();
  public readonly busy = input.required<boolean>();
  public readonly selected = output<string>();

  public readonly counts = signal<Record<string, number> | null | undefined>(undefined);
  private request = 0;

  // Refresh replaces the roster even if the selected team stays the same.
  public async ngOnChanges(changes: SimpleChanges) {
    if (!changes['team'] && !changes['groups']) return;
    const request = ++this.request;
    this.counts.set(undefined);
    if (!this.groups().length) return;
    try {
      const counts = await this.session().call<Record<string, number>>(
        'teams/' + encodeURIComponent(this.team()) + '/review-group-usage',
      );
      if (request === this.request) this.counts.set(counts);
    } catch {
      if (request === this.request) this.counts.set(null);
    }
  }
}

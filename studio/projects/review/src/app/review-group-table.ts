import { Component, input, OnChanges, output, signal, SimpleChanges } from "@angular/core";
import type { ReviewSession } from "./review-session";

interface GroupRow {
  id: string;
  name: string;
  reviewers: number;
  managers: number;
}

@Component({
  selector: "rl-review-group-table",
  templateUrl: "./review-group-table.html",
  styleUrl: "./review-group-table.scss",
})
export class ReviewGroupTable implements OnChanges {
  readonly groups = input.required<GroupRow[]>();
  readonly team = input.required<string>();
  readonly session = input.required<ReviewSession>();
  readonly busy = input.required<boolean>();
  readonly selected = output<string>();

  readonly counts = signal<Record<string, number> | null | undefined>(undefined);
  private request = 0;

  // Refresh replaces the roster even if the selected team stays the same.
  async ngOnChanges(changes: SimpleChanges) {
    if (!changes["team"] && !changes["groups"]) return;
    const request = ++this.request;
    this.counts.set(undefined);
    if (!this.groups().length) return;
    try {
      const counts = await this.session().call<Record<string, number>>(
        "teams/" + encodeURIComponent(this.team()) + "/review-group-usage",
      );
      if (request === this.request) this.counts.set(counts);
    } catch {
      if (request === this.request) this.counts.set(null);
    }
  }
}

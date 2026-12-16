import { Component, EventEmitter, inject, Input, OnChanges, Output, signal } from '@angular/core';
import { WorkflowApiService } from '../../../../core/api/workflow-api.service';
import { HTTPConfig, HTTPList, httpLists, listLimit, updateList } from '../../model/http-options';

@Component({
  selector: 'runloom-http-options',
  templateUrl: './http-options.component.html',
  styleUrl: './http-options.component.scss',
})
export class HttpOptions implements OnChanges {
  @Input({ required: true }) http!: HTTPConfig;
  @Input({ required: true }) stepId!: string;
  @Input() editable = false;
  @Output() httpChange = new EventEmitter<HTTPConfig>();

  private readonly api = inject(WorkflowApiService);
  readonly limit = listLimit;
  readonly secrets = signal<string[]>([]);
  readonly unavailable = signal(false);
  private requested = false;
  lists: HTTPList[] = [];

  ngOnChanges(): void {
    this.lists = httpLists(this.http);
    if (
      this.editable &&
      !this.requested &&
      this.lists.some((list) => list.key === 'allowed_secrets' && !list.malformed)
    ) {
      this.requested = true;
      this.api.secretNames().then(
        (names) => this.secrets.set(names),
        () => this.unavailable.set(true),
      );
    }
  }

  edit(list: HTTPList, index: number, value: string | null): void {
    if (!this.editable || list.malformed) return;
    this.httpChange.emit(updateList(this.http, list, index, value));
  }
}

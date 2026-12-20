import { Component, EventEmitter, inject, Input, OnChanges, Output, signal } from '@angular/core';
import { WorkflowApiService } from '../../../../core/api/workflow-api.service';
import { HTTPConfig, HTTPList, httpLists, listLimit, updateList } from '../../model/http-options';

@Component({
  selector: 'runloom-http-options',
  templateUrl: './http-options.component.html',
  styleUrl: './http-options.component.scss',
})
export class HttpOptions implements OnChanges {
  @Input({ required: true }) public http!: HTTPConfig;
  @Input({ required: true }) public stepId!: string;
  @Input() public editable = false;
  @Output() public httpChange = new EventEmitter<HTTPConfig>();

  private readonly api = inject(WorkflowApiService);
  public readonly limit = listLimit;
  public readonly secrets = signal<string[]>([]);
  public readonly unavailable = signal(false);
  private requested = false;
  public lists: HTTPList[] = [];

  public ngOnChanges(): void {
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

  public edit(list: HTTPList, index: number, value: string | null): void {
    if (!this.editable || list.malformed) return;
    this.httpChange.emit(updateList(this.http, list, index, value));
  }
}

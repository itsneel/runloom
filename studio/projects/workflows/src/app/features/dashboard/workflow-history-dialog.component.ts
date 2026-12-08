import { AfterViewInit, Component, ElementRef, EventEmitter, Input, Output, ViewChild, inject, signal } from '@angular/core';
import { UiIcon } from '@runloom/studio-platform';
import { WorkflowApiService } from '../../core/api/workflow-api.service';
import type { DefinitionHistory, DefinitionSummary } from '../../core/models/workflow.types';
import { PublishHistoryComponent } from '../../shared/components/publish-history/publish-history.component';

@Component({
  selector: 'runloom-workflow-history-dialog',
  imports: [PublishHistoryComponent, UiIcon],
  templateUrl: './workflow-history-dialog.component.html',
  styleUrl: './workflow-history-dialog.component.scss',
})
export class WorkflowHistoryDialog implements AfterViewInit {
  @Input({ required: true }) workflow!: DefinitionSummary;
  @Output() dismiss = new EventEmitter<void>();
  @ViewChild('dialog') dialog!: ElementRef<HTMLDialogElement>;
  private readonly api = inject(WorkflowApiService);
  readonly history = signal<DefinitionHistory | null>(null);
  readonly failed = signal(false);

  ngAfterViewInit(): void {
    this.dialog.nativeElement.showModal();
    void this.load();
  }

  async load(): Promise<void> {
    this.failed.set(false);
    try {
      this.history.set(await this.api.definitionHistory(this.workflow.id));
    } catch {
      this.failed.set(true);
    }
  }
}

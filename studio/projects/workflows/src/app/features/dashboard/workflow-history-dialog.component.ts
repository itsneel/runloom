import {
  AfterViewInit,
  Component,
  ElementRef,
  EventEmitter,
  Input,
  Output,
  ViewChild,
  inject,
  signal,
} from '@angular/core';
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
  @Input({ required: true }) public workflow!: DefinitionSummary;
  @Output() public dismiss = new EventEmitter<void>();
  @ViewChild('dialog') public dialog!: ElementRef<HTMLDialogElement>;
  private readonly api = inject(WorkflowApiService);
  public readonly history = signal<DefinitionHistory | null>(null);
  public readonly failed = signal(false);

  public ngAfterViewInit(): void {
    this.dialog.nativeElement.showModal();
    void this.load();
  }

  public async load(): Promise<void> {
    this.failed.set(false);
    try {
      this.history.set(await this.api.definitionHistory(this.workflow.id));
    } catch {
      this.failed.set(true);
    }
  }
}

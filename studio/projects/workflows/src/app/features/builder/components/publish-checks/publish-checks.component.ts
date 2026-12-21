import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  EventEmitter,
  Input,
  Output,
  ViewChild,
} from '@angular/core';
import { UiIcon } from '@runloom/studio-platform';
import type { WorkflowDefinition } from '../../../../core/models/workflow.types';
import { diagnosticLocation, type DebugChecks } from '../../state/debug-checks';
import type { StepLocation } from '../../model/workflow-tree';

@Component({
  changeDetection: ChangeDetectionStrategy.Default,
  selector: 'runloom-publish-checks',
  imports: [UiIcon],
  templateUrl: './publish-checks.component.html',
  styleUrl: './publish-checks.component.scss',
})
export class PublishChecks implements AfterViewInit {
  @Input() public checks!: DebugChecks;
  @Input() public definition!: WorkflowDefinition;
  @Output() public openNode = new EventEmitter<StepLocation>();
  @Output() public debug = new EventEmitter<void>();
  public readonly locate = diagnosticLocation;

  @ViewChild('dialog') private dialog!: ElementRef<HTMLDialogElement>;

  public close(): void {
    this.dialog.nativeElement.close();
    this.checks.close();
  }

  public approve(): void {
    if (!this.checks.canPublish) return;
    this.dialog.nativeElement.close();
    this.checks.approve();
  }

  public ngAfterViewInit(): void {
    this.dialog.nativeElement.showModal();
  }
}

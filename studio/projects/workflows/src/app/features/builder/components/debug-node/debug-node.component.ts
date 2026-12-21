import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  EventEmitter,
  Input,
  OnDestroy,
  Output,
  ViewChild,
} from '@angular/core';
import { JsonPipe } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { injectDialogs, WorkflowNodeIcon, UiIcon } from '@runloom/studio-platform';
import { stepLabel } from '../../model/node-presentation';
import { DebugNodeState } from '../../state/debug-node';

@Component({
  changeDetection: ChangeDetectionStrategy.Default,
  selector: 'runloom-debug-node',
  imports: [FormsModule, JsonPipe, WorkflowNodeIcon, UiIcon],
  templateUrl: './debug-node.component.html',
  styleUrl: './debug-node.component.scss',
})
export class DebugNode implements OnDestroy, AfterViewInit {
  @Input() public state!: DebugNodeState;
  @Input() public pinned = false;
  @Output() public dismiss = new EventEmitter<void>();
  @Output() public loadPin = new EventEmitter<void>();
  @Output() public pin = new EventEmitter<void>();
  public readonly label = stepLabel;
  public pane = 'Sample input';
  private readonly dialogs = injectDialogs();
  private element?: HTMLDialogElement;

  @ViewChild('dialog') private dialog!: ElementRef<HTMLDialogElement>;

  public ngAfterViewInit(): void {
    this.element = this.dialog.nativeElement;
    this.element.showModal();
    queueMicrotask(() => {
      if (this.element?.open) void this.state.run(true);
    });
  }

  public async close(): Promise<void> {
    if (
      this.state.dirty &&
      !(await this.dialogs.confirm('Discard edited test data?', {
        title: 'Close node test?',
        confirmText: 'Discard sample',
        cancelText: 'Keep editing',
        danger: true,
      }))
    )
      return;
    this.element?.close();
    this.dismiss.emit();
  }

  public ngOnDestroy(): void {
    this.state.dispose();
    this.element?.close();
  }
}

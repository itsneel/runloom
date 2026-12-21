import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  EventEmitter,
  Input,
  Output,
  ViewChild,
  ElementRef,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { JsonPipe } from '@angular/common';
import { UiIcon } from '@runloom/studio-platform';
import type { WorkflowDefinition } from '../../../../core/models/workflow.types';
import { diagnosticLocation } from '../../state/debug-checks';
import { parseObject } from '../../state/debug-node';
import { DebugSession, type Occurrence } from '../../state/debug-session';

@Component({
  changeDetection: ChangeDetectionStrategy.Default,
  selector: 'runloom-debugger',
  imports: [FormsModule, JsonPipe, UiIcon],
  templateUrl: './debugger.component.html',
  styleUrl: './debugger.component.scss',
})
export class DebuggerDock implements AfterViewInit {
  @Input() public session!: DebugSession;
  @Input() public definition!: WorkflowDefinition;
  @Input() public resumeId = '';
  @Input() public pin = '';
  @Output() public dismiss = new EventEmitter<void>();
  @Output() public testNode = new EventEmitter<boolean>();
  @Output() public checks = new EventEmitter<void>();
  @Output() public focusNode = new EventEmitter<string>();
  @Output() public usePin = new EventEmitter<void>();
  @Output() public unpin = new EventEmitter<void>();
  public eventPayload = '{}';
  public pane = 'Path';
  public override = '';
  private drag?: { y: number; height: number };

  @ViewChild('heading') private heading!: ElementRef<HTMLElement>;

  public ngAfterViewInit(): void {
    this.heading.nativeElement.focus({ preventScroll: true });
  }

  public dragStart(event: PointerEvent): void {
    (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
    this.drag = { y: event.clientY, height: this.session.height };
  }

  public resize(event: PointerEvent): void {
    if (this.drag) this.session.resize(this.drag.height + this.drag.y - event.clientY);
  }

  public dragEnd(): void {
    this.drag = undefined;
  }

  public name(id: string): string {
    const loc = diagnosticLocation(this.definition, id);
    return loc?.steps[loc.index].name || id;
  }

  public inspect(step: Occurrence): void {
    this.override = '';
    this.eventPayload = '{}';
    this.session.selected = step;
    this.pane = 'Output';
    this.focusNode.emit(step.node_id);
  }

  public applyOverride(): void {
    const value = parseObject(this.override);
    if (!value) {
      this.session.error = 'Enter a JSON object as the temporary output.';
      return;
    }
    void this.session.send('override', value, this.session.selected?.id);
    this.override = '';
  }
}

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
import { UiIcon, injectDialogs } from '@runloom/studio-platform';
import type { WorkflowDefinition } from '../../../../core/models/workflow.types';
import { diagnosticLocation } from '../../state/debug-checks';
import { parseObject } from '../../state/debug-node';
import { DebugSession, type Occurrence, liveCandidate } from '../../state/debug-session';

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

  private readonly dialogs = injectDialogs();

  public get liveRequest() {
    return liveCandidate(
      this.definition,
      this.session.state,
      this.session.selected,
      this.session.liveEnabled,
    );
  }

  public async reconcile(): Promise<void> {
    const pending = this.session.state?.pending_live;
    if (!pending || this.session.busy) return;
    const confirmed = await this.dialogs.confirm(
      'Confirm you checked the destination for ' +
        pending.node +
        ' and resolved any duplicate risk. This only clears the block. It does not send another request.',
      {
        title: 'Reconcile live request?',
        confirmText: 'I verified the outcome',
        cancelText: 'Cancel',
        danger: true,
      },
    );
    if (confirmed && this.session.state?.pending_live?.id === pending.id)
      await this.session.send('reconcile', pending.id);
  }

  public async confirmLive(): Promise<void> {
    const review = this.liveRequest;
    if (!review || this.session.busy) return;
    const ok = await this.dialogs.confirm(
      review.method +
        ' ' +
        review.url +
        ' · ' +
        review.occurrence +
        ' · One attempt. This sends real data and may create a charge, change records or incur fees. Stop cannot undo writes. No automatic retries. Consent expires in 30 seconds.',
      {
        title: 'Send a real HTTP request?',
        confirmText: 'Send once',
        cancelText: 'Cancel',
        danger: true,
      },
    );
    if (ok && this.session.visible) await this.session.authorize(review, this.definition);
  }

  public inspect(step: Occurrence): void {
    this.override = '';
    this.eventPayload = '{}';
    this.session.selected = step;
    this.pane = 'Output';
    if (step.path === this.session.state?.id + '/' + step.node_id)
      this.focusNode.emit(step.node_id);
  }

  public mockNested(): void {
    const result = parseObject(this.override);
    if (!result) {
      this.session.error = 'Enter a JSON object for this occurrence.';
      return;
    }
    void this.session.send('mock', result, this.session.selected?.id);
    this.override = '';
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

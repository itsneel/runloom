import {
  Component,
  ElementRef,
  EventEmitter,
  Input,
  Output,
  ViewChild,
  OnChanges,
  SimpleChanges,
  signal,
} from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { injectDialogs } from '@runloom/studio-platform';
import type {
  WorkflowDefinition,
  WorkflowSignalHandler,
} from '../../../../core/models/workflow.types';
import { allDefinitionSteps, availableID } from '../../model/workflow-tree';
import { slug } from '../../model/workflow-defaults';

@Component({
  selector: 'runloom-signal-handlers',
  imports: [CommonModule, FormsModule],
  templateUrl: './signal-handlers.component.html',
  styleUrl: './signal-handlers.component.scss',
})
export class SignalHandlers implements OnChanges {
  @Input({ required: true }) public definition!: WorkflowDefinition;
  @Input() public editable = false;
  @Input() public saving = false;
  @Output() public changed = new EventEmitter<void>();
  @Input() public beginEdit?: () => Promise<WorkflowDefinition | undefined>;
  @ViewChild('panel') public panel?: ElementRef<HTMLDialogElement>;
  public readonly acquiring = signal(false);
  public readonly dialogs = injectDialogs();
  public eventName = '';
  public externalOnly = false;
  public error = '';

  public ngOnChanges(changes: SimpleChanges): void {
    const previous = changes['definition']?.previousValue;
    if (previous && previous.id !== this.definition.id) {
      this.panel?.nativeElement.close();
      this.eventName = '';
      this.externalOnly = false;
      this.error = '';
    }
  }

  public open(): void {
    this.panel?.nativeElement.showModal();
  }

  public async startEditing(): Promise<void> {
    if (!this.beginEdit || this.acquiring() || this.saving) return;
    this.acquiring.set(true);
    this.error = '';
    try {
      if (!(await this.beginEdit()) && this.panel?.nativeElement.open)
        this.error = 'Could not start editing. Close On Signal to check the workflow status.';
    } finally {
      this.acquiring.set(false);
    }
  }

  private issue(name: string, ignore?: WorkflowSignalHandler): string {
    if (
      !/^[a-z][a-z0-9.-]{0,127}$/.test(name) ||
      ['signal', 'approval', 'callback', 'resume'].includes(name)
    )
      return 'Use a unique event name such as customer.updated. Internal transport names are reserved.';
    if (
      (this.definition.signal_handlers ?? []).some((h) => h !== ignore && h.signal_name === name) ||
      allDefinitionSteps(this.definition).some((s) => s.type === 'signal' && s.signal_name === name)
    )
      return 'This signal name already belongs to another handler or wait node.';
    return '';
  }

  public add(): void {
    if (!this.editable || this.saving) return;
    const name = this.eventName.trim();
    this.error = this.issue(name);
    if (this.error) return;
    if ((this.definition.signal_handlers?.length ?? 0) >= 20) {
      this.error = 'A workflow supports at most 20 signal handlers.';
      return;
    }
    const ids = new Set([
      ...allDefinitionSteps(this.definition).map((s) => s.id),
      ...(this.definition.signal_handlers ?? []).map((h) => h.id),
    ]);
    const id = availableID(slug('on-' + name), ids),
      end = availableID(id.slice(0, 50) + '-return', ids);
    (this.definition.signal_handlers ??= []).push({
      id,
      name,
      signal_name: name,
      ...(this.externalOnly && this.definition.kind !== 'child' ? { external_only: true } : {}),
      steps: [{ id: end, name: 'Return from handler', type: 'end', with: {} }],
    });
    this.eventName = '';
    this.externalOnly = false;
    this.changed.emit();
    this.focusHandler(id);
  }

  public edit(handler: WorkflowSignalHandler): void {
    this.error = this.issue(handler.signal_name, handler);
    this.changed.emit();
  }

  public async remove(handler: WorkflowSignalHandler): Promise<void> {
    if (!this.editable || this.saving) return;
    const definition = this.definition;
    if (
      !(await this.dialogs.confirm(
        'Remove this signal handler and its action path from the draft?',
        { title: 'Remove signal handler', confirmText: 'Remove handler', danger: true },
      ))
    )
      return;
    if (definition !== this.definition || !this.editable || this.saving) return;
    this.definition.signal_handlers = (this.definition.signal_handlers ?? []).filter(
      (h) => h !== handler,
    );
    this.changed.emit();
  }

  public focusHandler(id: string): void {
    const panel = this.panel?.nativeElement;
    if (!panel) return;
    if (!panel.open) panel.showModal();
    setTimeout(() =>
      panel.querySelector<HTMLInputElement>('[data-handler-id="' + CSS.escape(id) + '"]')?.focus(),
    );
  }
}

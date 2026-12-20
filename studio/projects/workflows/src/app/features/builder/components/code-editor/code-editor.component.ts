import { CodeWorkspace } from './code-workspace.component';
import { beautify, objectInput } from '../../model/code-tools';
import { CommonModule } from '@angular/common';
import {
  ChangeDetectorRef,
  Component,
  EventEmitter,
  Input,
  OnChanges,
  OnDestroy,
  ViewChild,
  Output,
  inject,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { WorkflowStep } from '../../../../core/models/workflow.types';
import { WorkflowApiService } from '../../../../core/api/workflow-api.service';

@Component({
  selector: 'runloom-code-editor',
  imports: [CommonModule, FormsModule, CodeWorkspace],
  styleUrl: './code-editor.component.scss',
  templateUrl: './code-editor.component.html',
})
export class CodeEditor implements OnChanges, OnDestroy {
  @Input({ required: true }) public step!: WorkflowStep;
  @Input() public editable = false;
  @Output() public changed = new EventEmitter<void>();
  private readonly api = inject(WorkflowApiService);
  private readonly detector = inject(ChangeDetectorRef);
  private generation = 0;
  public sample = '{"name":"Runloom"}';
  public busy = false;
  public result?: { signature: string; text: string; error: boolean };

  @Input({ required: true }) public definitionId!: string;
  @Input({ required: true }) public saveDraft!: (
    step: WorkflowStep,
    source: string,
  ) => Promise<void>;
  @ViewChild('workspace') private workspace?: CodeWorkspace;
  public expanded = false;

  public requestClose() {
    if (this.workspace) this.workspace.close();
    else this.expanded = false;
  }

  public formatting = false;
  public formatError = '';
  public original?: string;

  public undoFormat(event: KeyboardEvent) {
    if (
      this.editable &&
      this.original !== undefined &&
      (event.ctrlKey || event.metaKey) &&
      !event.shiftKey &&
      event.key.toLowerCase() === 'z'
    ) {
      event.preventDefault();
      event.stopPropagation();
      this.setSource(this.original);
    }
  }

  public async format() {
    if (!this.editable || this.formatting) return;
    const source = this.step.code?.source ?? '',
      token = this.generation;
    this.formatting = true;
    this.formatError = '';
    try {
      const formatted = await beautify(source);
      if (
        this.editable &&
        token === this.generation &&
        source === this.step.code?.source &&
        source !== formatted
      ) {
        this.setSource(formatted);
        this.original = source;
      }
    } catch (error) {
      if (token === this.generation)
        this.formatError = error instanceof Error ? error.message : 'Unable to format code.';
    } finally {
      this.formatting = false;
      this.detector.markForCheck();
    }
  }

  public get signature(): string {
    return JSON.stringify([this.step.id, this.step.code, this.sample]);
  }

  public ngOnChanges(): void {
    this.original = undefined;
    this.formatError = '';
    this.generation++;
    this.busy = false;
    this.result = undefined;
  }

  public ngOnDestroy(): void {
    this.generation++;
  }

  public setSource(source: string): void {
    if (!this.editable) return;
    this.original = undefined;
    this.formatError = '';
    this.step.code = { runtime: 'quickjs-ng-0.11.0-v1', source };
    this.result = undefined;
    this.changed.emit();
  }

  public async test(): Promise<void> {
    if (!this.editable || this.busy || !this.step.code) return;
    const signature = this.signature,
      generation = this.generation;
    this.busy = true;
    this.result = undefined;
    try {
      const input = objectInput(this.sample);
      const response = await this.api.testCode(
        { ...this.step.code },
        input as Record<string, unknown>,
      );
      if (generation === this.generation && signature === this.signature)
        this.result = { signature, text: JSON.stringify(response.output, null, 2), error: false };
    } catch (error: unknown) {
      const failure = error as { error?: { detail?: string }; message?: string };
      if (generation === this.generation && signature === this.signature)
        this.result = {
          signature,
          text: failure.error?.detail || failure.message || 'JavaScript test failed.',
          error: true,
        };
    } finally {
      if (generation === this.generation) {
        this.busy = false;
        this.detector.markForCheck();
      }
    }
  }
}

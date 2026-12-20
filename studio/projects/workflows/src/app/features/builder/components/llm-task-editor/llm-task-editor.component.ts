import { CommonModule } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { AuthService } from '@runloom/studio-platform';
import { Component, inject, signal, DestroyRef, EventEmitter, Input, Output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import type { WorkflowStep } from '../../../../core/models/workflow.types';

@Component({
  selector: 'runloom-llm-task-editor',
  imports: [CommonModule, FormsModule],
  templateUrl: './llm-task-editor.component.html',
  styleUrl: './llm-task-editor.component.scss',
})
export class LLMTaskEditor {
  @Input({ required: true }) public step!: WorkflowStep;
  @Input() public editable = false;
  @Output() public changed = new EventEmitter<void>();
  public readonly vectors = signal<Array<{ id: string; name: string }>>([]);
  public readonly unavailable = signal(false);

  public constructor() {
    const auth = inject(AuthService);
    const sub = inject(HttpClient)
      .get<{ items: Array<{ id: string; name: string; provider: string; enabled: boolean }> }>(
        '/api/v1/studio/orgs/' +
          encodeURIComponent(auth.organizationId()) +
          '/teams/' +
          encodeURIComponent(auth.teamId()) +
          '/connections',
      )
      .subscribe({
        next: (r) =>
          this.vectors.set(
            r.items.filter(
              (c) => c.enabled && ['pgvector', 'pinecone', 'qdrant'].includes(c.provider),
            ),
          ),
        error: () => this.unavailable.set(true),
      });
    inject(DestroyRef).onDestroy(() => sub.unsubscribe());
  }

  public setVector(id: string) {
    if (!this.editable) return;
    if (id)
      this.step.vector_search = {
        connection_id: id,
        embedding: '$' + '{input.embedding}',
        limit: 4,
      };
    else delete this.step.vector_search;
    this.changed.emit();
  }

  public setMode(managed: boolean) {
    const q = this.step.vector_search;
    if (!this.editable || !q) return;
    this.step.vector_search = {
      connection_id: q.connection_id,
      limit: q.limit,
      ...(managed
        ? { question: '$' + '{input.question}' }
        : { embedding: '$' + '{input.embedding}' }),
    };
    this.changed.emit();
  }

  public filterCount() {
    return Object.keys(this.step.vector_search?.filter ?? {}).length;
  }

  public filterRow(): [string, string] | undefined {
    return Object.entries(this.step.vector_search?.filter ?? {})[0];
  }

  public filter(key: string, value: string) {
    if (!this.editable || !this.step.vector_search) return;
    this.step.vector_search.filter = key ? { [key]: value } : {};
    this.changed.emit();
  }

  public setKind(kind: string): void {
    if (!this.editable) return;
    if (!kind) delete this.step.llm_task;
    else {
      this.step.llm_task = { kind: kind as NonNullable<WorkflowStep['llm_task']>['kind'] };
      if (kind === 'extract')
        this.step.llm_task.fields = [
          { name: 'value', type: 'string', description: 'The value to extract' },
        ];
      if (kind === 'classify') this.step.llm_task.labels = ['routine', 'escalation'];
    }
    this.changed.emit();
  }

  public setLabels(text: string): void {
    if (!this.editable || !this.step.llm_task) return;
    this.step.llm_task.labels = text
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean);
    this.changed.emit();
  }

  public addField(): void {
    if (!this.editable || !this.step.llm_task) return;
    this.step.llm_task.fields ??= [];
    this.step.llm_task.fields.push({
      name: `field_${this.step.llm_task.fields.length + 1}`,
      type: 'string',
    });
    this.changed.emit();
  }

  public removeField(index: number): void {
    if (!this.editable) return;
    this.step.llm_task?.fields?.splice(index, 1);
    this.changed.emit();
  }
}

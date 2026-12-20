import { Component, EventEmitter, Input, Output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ReviewFields,
  reviewActions,
  reviewActionLabels,
  reviewVisible,
} from '@runloom/studio-platform';
import type {
  ReviewAnswers,
  ReviewCondition,
  ReviewField,
  ReviewMode,
  ReviewValue,
} from '@runloom/studio-platform';
import type { WorkflowStep } from '../../core/models/workflow.types';

@Component({
  selector: 'rl-review-form-editor',
  imports: [FormsModule, ReviewFields],
  templateUrl: './review-form-editor.html',
  styleUrl: './review-form-editor.scss',
})
export class ReviewFormEditor {
  @Input({ required: true }) public step!: WorkflowStep;
  @Input() public sampleInput = '{}';
  @Output() public changed = new EventEmitter<void>();
  @Output() public requireUpload = new EventEmitter<void>();
  public preview = false;
  public previewPrompt = '';
  public previewEvidence = '';

  public previewNeedsFile() {
    return (
      !!this.step.review_upload &&
      reviewVisible(this.step.review_form?.upload_when, this.previewFields, this.answers)
    );
  }
  public answers: ReviewAnswers = {};
  public previewFields: ReviewField[] = [];
  public modes: ReviewMode[] = ['approval', 'input', 'verify', 'file'];
  public labels = {
    approval: 'Approval decision',
    input: 'Collect inputs',
    verify: 'Verify values',
    file: 'Collect a file',
  };
  public actions = reviewActions;
  public actionLabels = reviewActionLabels;

  public update() {
    this.preview = false;
    this.changed.emit();
  }

  public mode(value: ReviewMode) {
    const form = this.step.review_form;
    this.step.review_form = { ...form, mode: value, reason_on: [] };
    if (value === 'file') {
      delete this.step.review_form.upload_when;
      if (!this.step.review_upload) this.requireUpload.emit();
    }
    if (value !== 'approval') this.step.on_timeout = 'fail';
    this.update();
  }

  public addSection(name: string) {
    name = name.trim();
    const form = this.step.review_form;
    if (!name || !form || form.sections?.includes(name)) return;
    form.sections = [...(form.sections || []), name];
    this.update();
  }

  public removeSection(name: string) {
    const form = this.step.review_form!;
    form.sections = form.sections?.filter((s) => s !== name);
    for (const field of this.step.review_fields || [])
      if (field.section === name) delete field.section;
    this.update();
  }

  public add() {
    (this.step.review_fields ??= []).push({ key: '', label: '', type: 'text' });
    this.update();
  }

  public type(field: ReviewField, type: ReviewField['type']) {
    field.type = type;
    if (type !== 'choice') delete field.choices;
    this.update();
  }

  public options(index: number) {
    return (this.step.review_fields || [])
      .slice(0, index)
      .filter((f) => f.key && !f.when)
      .flatMap((f) =>
        [...(f.source ? ['changed'] : []), ...(f.type === 'boolean' ? ['checked'] : [])].map(
          (test) => f.key + ' ' + test,
        ),
      );
  }

  public condition(value: string): ReviewCondition | undefined {
    if (!value) return undefined;
    const [field, test] = value.split(' ');
    return { field, test: test as ReviewCondition['test'] };
  }

  public requireReason(action: string, on: boolean) {
    const form = this.step.review_form!;
    form.reason_on = (form.reason_on || []).filter((a) => a !== action);
    if (on) form.reason_on.push(action);
    this.update();
  }

  public togglePreview() {
    this.preview = !this.preview;
    if (!this.preview) return;
    let input: unknown;
    try {
      input = JSON.parse(this.sampleInput);
    } catch {
      input = {};
    }

    const lookup = (path: string) =>
      path
        .split('.')
        .reduce<unknown>(
          (o, k) =>
            o && typeof o === 'object' && Object.hasOwn(o, k)
              ? (o as Record<string, unknown>)[k]
              : undefined,
          input,
        );

    const render = (text: string) =>
      text.replace(/\$\{input\.([\w.-]+)\}/g, (expression, path: string) => {
        const value = lookup(path);
        return value === undefined ? expression : String(value);
      });
    this.previewPrompt = render(this.step.prompt || '');
    this.previewEvidence = render(this.step.review_evidence || '');
    this.previewFields = (this.step.review_fields || []).map((f) => {
      const path = f.source?.match(/^\$\{input\.([\w.-]+)\}$/)?.[1];
      const value = path
        ? lookup(path)
        : f.source && !f.source.includes('${steps.')
          ? render(f.source)
          : undefined;
      return {
        ...f,
        value: ['string', 'number', 'boolean'].includes(typeof value)
          ? (value as ReviewValue)
          : undefined,
      };
    });
    this.answers = Object.fromEntries(
      this.previewFields.filter((f) => f.value !== undefined).map((f) => [f.key, f.value]),
    );
  }
}

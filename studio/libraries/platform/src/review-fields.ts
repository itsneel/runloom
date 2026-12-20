import { Component, input, output } from '@angular/core';
export type ReviewValue = string | number | boolean;
export type ReviewAnswers = Partial<Record<string, ReviewValue>>;
export type ReviewMode = 'approval' | 'input' | 'verify' | 'file';
export interface ReviewCondition {
  field: string;
  test: 'changed' | 'checked';
}
export interface ReviewForm {
  mode: ReviewMode;
  sections?: string[];
  reason_on?: string[];
  upload_when?: ReviewCondition;
}
export interface ReviewField {
  key: string;
  label: string;
  type: 'text' | 'number' | 'boolean' | 'multiline' | 'choice';
  source?: string;
  value?: ReviewValue;
  section?: string;
  optional?: boolean;
  read_only?: boolean;
  choices?: string[];
  when?: ReviewCondition;
}
export const reviewActions: Record<ReviewMode, string> = {
  approval: 'approve',
  input: 'submit',
  verify: 'confirm',
  file: 'submit_file',
};
export const reviewActionLabels: Record<string, string> = {
  approve: 'Approve',
  reject: 'Reject',
  submit: 'Submit',
  confirm: 'Confirm values',
  submit_file: 'Submit file',
};

export function reviewVisible(
  condition: ReviewCondition | undefined,
  fields: ReviewField[],
  answers: ReviewAnswers,
): boolean {
  if (!condition) return true;
  const field = fields.find((f) => f.key === condition.field);
  if (!field) return false;
  const value = field.read_only ? field.value : answers[field.key];
  return (
    value !== undefined && (condition.test === 'checked' ? value === true : value !== field.value)
  );
}

export function reviewValues(fields: ReviewField[], answers: ReviewAnswers): ReviewAnswers {
  return Object.fromEntries(
    fields
      .filter(
        (f) =>
          reviewVisible(f.when, fields, answers) &&
          (f.read_only ? f.value : answers[f.key]) !== undefined,
      )
      .map((f) => [f.key, f.read_only ? f.value : answers[f.key]]),
  );
}
@Component({
  selector: 'rl-review-fields',
  templateUrl: './review-fields.html',
  styleUrl: './review-fields.scss',
})
export class ReviewFields {
  public readonly fields = input.required<ReviewField[]>();
  public readonly sections = input<string[]>([]);
  public readonly values = input.required<ReviewAnswers>();
  public readonly valuesChange = output<ReviewAnswers>();
  public readonly errors = input(false);

  public groups() {
    return [...this.sections(), '']
      .map((name) => ({
        name,
        fields: this.fields().filter(
          (f) => (f.section || '') === name && reviewVisible(f.when, this.fields(), this.values()),
        ),
      }))
      .filter((s) => s.fields.length);
  }

  public invalid(f: ReviewField) {
    const v = this.values()[f.key];
    return !f.optional && !f.read_only && (v === undefined || (typeof v === 'string' && !v.trim()));
  }

  public edit(f: ReviewField, raw: string) {
    const next = { ...this.values() };
    if (raw === '') delete next[f.key];
    else
      next[f.key] = f.type === 'number' ? Number(raw) : f.type === 'boolean' ? raw === 'true' : raw;
    this.valuesChange.emit(next);
  }
}

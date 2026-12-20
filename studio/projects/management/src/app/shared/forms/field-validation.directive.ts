import {
  afterEveryRender,
  Directive,
  ElementRef,
  inject,
  OnDestroy,
  Renderer2,
} from '@angular/core';

let nextHintID = 0;

@Directive({ selector: '[rlValidate]', exportAs: 'rlValidate' })
export class FieldValidation implements OnDestroy {
  private readonly root = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly renderer = inject(Renderer2);
  private readonly hints = new Map<HTMLElement, HTMLElement>();

  public constructor() {
    // Recheck marked fields after Angular has applied input and cross-field changes.
    afterEveryRender(() => {
      for (const field of this.hints.keys()) this.mark(field, this.message(field));
    });
  }

  public validate(): boolean {
    let first: HTMLElement | undefined;
    for (const field of this.root.querySelectorAll<HTMLElement>(
      'input, select, textarea, [data-field-error]',
    )) {
      const message = this.message(field);
      this.mark(field, message);
      if (message) first ??= field;
    }
    if (first) {
      const details = first.closest('details');
      if (details) details.open = true;
      first.focus();
    }
    return !first;
  }

  // A feature validator can identify the control when it detects a domain error.
  public reject(name: string, message: string): void {
    const field = this.root.querySelector<
      HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement
    >(`[name="${CSS.escape(name)}"]`);
    if (!field) return;
    this.rejected = { field, value: field.value, message };
    this.mark(field, message);
    field.focus();
  }

  private rejected?: { field: HTMLElement; value: string; message: string };

  public clear(): void {
    this.rejected = undefined;
    for (const field of this.hints.keys()) this.mark(field, '');
  }

  public ngOnDestroy(): void {
    this.clear();
  }

  private message(field: HTMLElement): string {
    if (!this.root.contains(field) || field.matches(':disabled, [readonly]')) return '';
    if (field.dataset['fieldError']) return field.dataset['fieldError'];
    if (
      field instanceof HTMLInputElement ||
      field instanceof HTMLSelectElement ||
      field instanceof HTMLTextAreaElement
    ) {
      if (field === this.rejected?.field) {
        if (field.value === this.rejected.value) return this.rejected.message;
        this.rejected = undefined;
      }
      if (!field.willValidate) return '';
      return field.validationMessage;
    }
    return '';
  }

  private mark(field: HTMLElement, message: string): void {
    let hint = this.hints.get(field);
    if (!message) {
      if (!hint) return;
      const hintID = hint.id;
      const descriptions = (field.getAttribute('aria-describedby') || '')
        .split(/\s+/)
        .filter((id) => id && id !== hintID);
      if (descriptions.length) field.setAttribute('aria-describedby', descriptions.join(' '));
      else field.removeAttribute('aria-describedby');
      field.removeAttribute('aria-invalid');
      hint.remove();
      this.hints.delete(field);
      return;
    }
    if (!hint) {
      hint = this.renderer.createElement('small') as HTMLElement;
      hint.id = 'field-error-' + ++nextHintID;
      hint.className = 'validation-hint';
      const label = field.closest('label');
      if (label) {
        // The hint is a description, separate from the field's accessible name.
        hint.setAttribute('aria-hidden', 'true');
        label.append(hint);
      } else {
        field.after(hint);
      }
      field.setAttribute('aria-invalid', 'true');
      field.setAttribute(
        'aria-describedby',
        [field.getAttribute('aria-describedby'), hint.id].filter(Boolean).join(' '),
      );
      this.hints.set(field, hint);
    }
    if (hint.textContent !== message) hint.textContent = message;
  }
}

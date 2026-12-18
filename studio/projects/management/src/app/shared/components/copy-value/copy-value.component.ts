import { Component, Input, OnChanges, OnDestroy, signal } from '@angular/core';
import { TableAction } from '@runloom/studio-platform';

@Component({
  selector: 'runloom-copy-value',
  imports: [TableAction],
  templateUrl: './copy-value.component.html',
  styleUrl: './copy-value.component.scss',
})
export class CopyValue implements OnChanges, OnDestroy {
  @Input({ required: true }) value = '';
  @Input({ required: true }) label = '';
  @Input() iconOnly = false;

  readonly feedback = signal<'copied' | 'manual' | ''>('');
  private timer?: ReturnType<typeof setTimeout>;
  private request = 0;

  async copy(): Promise<void> {
    if (!this.value) return;
    const request = ++this.request;
    clearTimeout(this.timer);
    try {
      await navigator.clipboard.writeText(this.value);
      if (request !== this.request) return;
      this.feedback.set('copied');
      this.timer = setTimeout(() => this.feedback.set(''), 2000);
    } catch {
      if (request === this.request) this.feedback.set('manual');
    }
  }

  ngOnChanges(): void {
    this.reset();
  }

  ngOnDestroy(): void {
    this.reset();
  }

  private reset(): void {
    this.request++;
    clearTimeout(this.timer);
    this.feedback.set('');
  }
}

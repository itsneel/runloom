import {
  ChangeDetectorRef,
  Component,
  ElementRef,
  EventEmitter,
  Input,
  OnChanges,
  OnDestroy,
  Output,
  inject,
} from '@angular/core';

export type NoticeTone = 'success' | 'error' | 'info' | 'warning';

/** Shared feedback surface. Errors and inline guidance never disappear on a timer. */
@Component({
  selector: 'runloom-notice',
  templateUrl: './notice.html',
  styleUrl: './notice.scss',
  host: { '[class.toast]': 'floating', '[attr.data-tone]': 'tone' },
})
export class Notice implements OnChanges, OnDestroy {
  @Input() public message = '';
  @Input() public title = '';
  @Input() public tone: NoticeTone = 'info';
  @Input() public floating = false;
  @Input() public dismissible = true;
  @Input() public revision = 0;
  @Input() public dismissLabel = 'Dismiss notification';
  @Output() public dismissed = new EventEmitter<void>();
  private readonly element = inject(ElementRef<HTMLElement>);
  private readonly cd = inject(ChangeDetectorRef);
  private timer?: ReturnType<typeof setTimeout>;
  private remaining = 6000;
  private started = 0;
  private hovered = false;
  private focused = false;

  public get heading(): string {
    return (
      this.title ||
      {
        success: 'All set',
        error: 'Something needs your attention',
        info: 'Good to know',
        warning: 'Before you continue',
      }[this.tone]
    );
  }

  public get timed(): boolean {
    return this.floating && this.dismissible && this.tone === 'success';
  }

  public get paused(): boolean {
    return this.hovered || this.focused;
  }

  public ngOnChanges(): void {
    this.clear();
    this.remaining = 6000;
    this.resume();
  }

  public ngOnDestroy(): void {
    this.clear();
  }

  public close(): void {
    this.clear();
    this.dismissed.emit();
    this.cd.markForCheck();
  }

  public hover(value: boolean): void {
    this.hovered = value;
    this.updateTimer();
  }

  public focus(value: boolean, event?: FocusEvent): void {
    if (
      !value &&
      event?.relatedTarget instanceof Node &&
      this.element.nativeElement.contains(event.relatedTarget)
    )
      return;
    this.focused = value;
    this.updateTimer();
  }

  private updateTimer(): void {
    if (this.paused) {
      if (this.timer !== undefined)
        this.remaining = Math.max(0, this.remaining - (performance.now() - this.started));
      this.clear();
    } else this.resume();
  }

  private resume(): void {
    if (!this.timed || this.paused || this.timer !== undefined) return;
    this.started = performance.now();
    this.timer = setTimeout(() => this.close(), this.remaining);
  }

  private clear(): void {
    if (this.timer !== undefined) clearTimeout(this.timer);
    this.timer = undefined;
  }
}

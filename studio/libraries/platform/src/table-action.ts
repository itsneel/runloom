import { Component, ElementRef, Input, OnDestroy, ViewChild, inject } from '@angular/core';
import { UiIcon } from './ui-icon';

@Component({
  selector: 'button[rlTableAction]',
  imports: [UiIcon],
  templateUrl: './table-action.html',
  styleUrl: './table-action.scss',
  host: {
    '[attr.aria-label]': 'actionLabel',
    '(pointerenter)': 'showTip()',
    '(pointerleave)': 'hideTip()',
    '(focus)': 'showTip()',
    '(blur)': 'hideTip()',
    '(click)': 'hideTip()',
    '(keydown.escape)': 'hideTip()',
  },
})
export class TableAction implements OnDestroy {
  @Input({ required: true }) public rlTableAction!: string;
  @Input({ required: true }) public actionLabel!: string;
  @ViewChild('tip') private tip?: ElementRef<HTMLElement>;
  private readonly button = inject<ElementRef<HTMLButtonElement>>(ElementRef);

  public showTip(): void {
    const tip = this.tip?.nativeElement;
    if (!tip || tip.matches(':popover-open')) return;
    tip.showPopover();
    const bounds = this.button.nativeElement.getBoundingClientRect();
    const left = bounds.left + (bounds.width - tip.offsetWidth) / 2;
    const above = bounds.top - tip.offsetHeight - 5;
    tip.style.left =
      Math.max(4, Math.min(left, document.documentElement.clientWidth - tip.offsetWidth - 4)) +
      'px';
    tip.style.top = (above >= 4 ? above : bounds.bottom + 5) + 'px';
    window.addEventListener('scroll', this.hideTip, true);
    window.addEventListener('resize', this.hideTip);
  }

  public readonly hideTip = (): void => {
    this.tip?.nativeElement.hidePopover();
    window.removeEventListener('scroll', this.hideTip, true);
    window.removeEventListener('resize', this.hideTip);
  };

  public ngOnDestroy(): void {
    this.hideTip();
  }
}

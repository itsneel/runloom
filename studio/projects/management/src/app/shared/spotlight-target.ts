import {
  Directive,
  ElementRef,
  Injectable,
  afterNextRender,
  inject,
  input,
  output,
} from '@angular/core';
import { Router } from '@angular/router';

// Scoped to a single management navigation. A refresh after editing must not reopen the form.
@Injectable()
export class SpotlightFocus {
  private readonly router = inject(Router);
  private readonly params = this.router.parseUrl(this.router.url).queryParamMap;
  private consumed = false;

  public id(kind: string) {
    return !this.consumed && this.params.get('kind') === kind ? this.params.get('focus') || '' : '';
  }

  public take(kind: string) {
    const id = this.id(kind);
    if (id) this.consumed = true;
    return id;
  }
}

@Directive({ selector: '[rlSpotlightTarget]' })
export class SpotlightTarget {
  public readonly rlSpotlightTarget = input.required<string>();
  public readonly targetId = input.required<string | undefined>();
  public readonly targeted = output<void>();
  private readonly spotlight = inject(SpotlightFocus, { optional: true });
  private readonly element = inject(ElementRef<HTMLElement>);

  public constructor() {
    afterNextRender(() => {
      const kind = this.rlSpotlightTarget();
      if (!this.spotlight || !this.targetId() || this.spotlight.id(kind) !== this.targetId())
        return;
      this.spotlight.take(kind);
      const el = this.element.nativeElement;
      el.tabIndex = -1;
      el.focus({ preventScroll: true });
      el.scrollIntoView({ block: 'center' });
      el.animate(
        [{ backgroundColor: 'var(--rl-accent-line)' }, { backgroundColor: 'transparent' }],
        2500,
      );
      this.targeted.emit();
    });
  }
}

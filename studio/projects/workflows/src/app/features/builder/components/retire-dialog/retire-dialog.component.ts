import {
  Component,
  ElementRef,
  ViewChild,
  OnDestroy,
  ChangeDetectorRef,
  inject,
} from '@angular/core';
import { FormsModule } from '@angular/forms';

import type { RetirementConsent, ParentReference } from '../../../../core/models/workflow.types';

@Component({
  selector: 'runloom-retire-dialog',
  imports: [FormsModule],
  templateUrl: './retire-dialog.component.html',
  styleUrl: './retire-dialog.component.scss',
})
export class RetireDialog implements OnDestroy {
  @ViewChild('dialog') private dialog!: ElementRef<HTMLDialogElement>;
  private readonly cd = inject(ChangeDetectorRef);
  private resolve?: (result: RetirementConsent | null) => void;
  public phrase = '';
  public confirmation = '';
  public reason = '';
  public parents: ParentReference[] = [];

  public get validReason() {
    return !!this.reason.trim() && new TextEncoder().encode(this.reason.trim()).length <= 500;
  }

  public ask(name: string): Promise<RetirementConsent | null> {
    if (this.dialog.nativeElement.open) return Promise.resolve(null);
    this.phrase = 'retire/' + name;
    this.reason = this.confirmation = '';
    this.parents = [];
    this.cd.detectChanges();
    this.dialog.nativeElement.showModal();
    return new Promise((resolve) => {
      this.resolve = resolve;
    });
  }

  public blocked(parents: ParentReference[]) {
    this.parents = parents;
    this.cd.detectChanges();
    this.dialog.nativeElement.showModal();
  }

  public finish(confirm = false) {
    if (confirm && (this.confirmation !== this.phrase || !this.validReason || this.parents.length))
      return;
    this.dialog.nativeElement.close();
    this.resolve?.(
      confirm ? { confirmation: this.confirmation, reason: this.reason.trim() } : null,
    );
    this.resolve = undefined;
  }

  public ngOnDestroy() {
    this.resolve?.(null);
  }
}

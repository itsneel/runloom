import { Component, ElementRef, OnDestroy, ViewChild } from '@angular/core';

@Component({
  selector: 'runloom-publish-dialog',
  templateUrl: './publish-dialog.component.html',
  styleUrl: './publish-dialog.component.scss',
})
export class PublishDialog implements OnDestroy {
  @ViewChild('dialog') private dialog!: ElementRef<HTMLDialogElement>;
  @ViewChild('message') private message!: ElementRef<HTMLInputElement>;
  private resolve?: (value: string | null) => void;

  public ask(initial: string): Promise<string | null> {
    if (this.resolve) return Promise.resolve(null);
    const field = this.message.nativeElement;
    field.value = initial;
    field.setCustomValidity('');
    this.dialog.nativeElement.showModal();
    field.select();
    return new Promise((resolve) => {
      this.resolve = resolve;
    });
  }

  public submit(event: Event): void {
    event.preventDefault();
    const field = this.message.nativeElement;
    const value = field.value.trim();
    if (!value || new TextEncoder().encode(value).length > 500) {
      field.setCustomValidity('Enter a commit message of up to 500 UTF-8 bytes.');
      field.reportValidity();
      return;
    }
    this.finish(value);
  }

  public finish(value: string | null): void {
    this.dialog.nativeElement.close();
    this.resolve?.(value);
    this.resolve = undefined;
  }

  public ngOnDestroy(): void {
    this.resolve?.(null);
  }
}

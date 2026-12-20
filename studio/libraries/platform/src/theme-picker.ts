import { Component, ElementRef, Input, ViewChild, inject } from '@angular/core';
import { ThemePreference, ThemeService } from './theme.service';
import { UiIcon } from './ui-icon';

@Component({
  selector: 'runloom-theme-picker',
  imports: [UiIcon],
  templateUrl: './theme-picker.html',
  styleUrl: './theme-picker.scss',
})
export class ThemePicker {
  @Input() public compact = false;
  @ViewChild('panel') public panel?: ElementRef<HTMLElement>;
  @ViewChild('trigger') public trigger?: ElementRef<HTMLButtonElement>;
  public readonly theme = inject(ThemeService);
  public readonly options = [
    { value: 'light' as const, label: 'Light', icon: 'sun' },
    { value: 'dark' as const, label: 'Dark', icon: 'moon' },
    { value: 'system' as const, label: 'System', icon: 'monitor' },
  ];
  public left = 12;
  public bottom = 80;

  public position(button: HTMLElement): void {
    const rect = button.getBoundingClientRect();
    this.left = Math.max(8, Math.min(rect.left, window.innerWidth - 220));
    this.bottom = Math.max(
      8,
      Math.min(window.innerHeight - rect.top + 8, window.innerHeight - 250),
    );
  }

  public choose(value: ThemePreference): void {
    this.theme.setPreference(value);
    this.panel?.nativeElement.hidePopover();
    this.trigger?.nativeElement.focus();
  }
}

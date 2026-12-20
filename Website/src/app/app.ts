import { Component, computed, HostListener, OnDestroy, signal } from '@angular/core';
import { Templates } from './templates';
import { Features } from './features';
import { Icon } from './icon';
import { definitionFor, faqs, scenarios, siteConfig } from './content';
import { studioDestination } from './studio-destination';

@Component({
  selector: 'site-root',
  imports: [Icon, Features, Templates],
  templateUrl: './app.html',
  styleUrl: './app.scss',
})
export class App implements OnDestroy {
  public readonly templatesPage = new URLSearchParams(location.search).get('page') === 'templates';
  public readonly featuresPage = new URLSearchParams(location.search).get('page') === 'features';

  public constructor() {
    if (this.templatesPage) document.title = 'Workflow templates — Runloom';
    if (this.featuresPage) document.title = 'Features — Runloom';
  }

  public readonly config = {
    ...siteConfig,
    studioUrl: studioDestination(
      document.querySelector<HTMLMetaElement>('meta[name="runloom-studio-url"]')?.content,
      siteConfig.studioUrl,
    ),
  };
  public readonly scenarios = scenarios;
  public readonly faqs = faqs;
  public readonly selected = signal(0);
  public readonly scenario = computed(() => this.scenarios[this.selected()]);
  public readonly json = computed(() => JSON.stringify(definitionFor(this.scenario()), null, 2));
  public readonly jsonVisible = signal(false);
  public readonly mobileMenu = signal(false);
  public readonly stage = signal(-1);
  public readonly inspecting = signal(2);
  public readonly running = signal(false);
  public readonly copyMessage = signal('');
  public readonly message = computed(() =>
    this.stage() < 0
      ? 'A little structure. A lot of possibility.'
      : this.stage() === 2
        ? this.scenario().gate
        : this.stage() === 5
          ? 'Workflow complete. Every step accounted for.'
          : 'Moving the work forward…',
  );
  private timer?: ReturnType<typeof setTimeout>;
  private copyTimer?: ReturnType<typeof setTimeout>;

  public selectScenario(index: number): void {
    this.reset();
    this.selected.set(index);
    this.inspecting.set(2);
    this.copyMessage.set('');
  }

  public reset(): void {
    clearTimeout(this.timer);
    this.stage.set(-1);
    this.running.set(false);
  }

  public start(): void {
    this.reset();
    this.jsonVisible.set(false);
    this.running.set(true);
    this.stage.set(0);
    this.inspecting.set(0);
    this.advance();
  }

  private advance(): void {
    this.timer = setTimeout(() => {
      this.stage.update((value) => value + 1);
      this.inspecting.set(Math.min(this.stage(), 4));
      if (this.stage() === 2 || this.stage() === 5) this.running.set(false);
      else this.advance();
    }, 650);
  }

  public continueDemo(): void {
    if (this.stage() !== 2 || this.running()) return;
    this.running.set(true);
    this.stage.set(3);
    this.inspecting.set(3);
    this.advance();
  }

  public async copyJSON(): Promise<void> {
    clearTimeout(this.copyTimer);
    try {
      await navigator.clipboard.writeText(this.json());
      this.copyMessage.set('JSON copied');
    } catch {
      this.copyMessage.set('Select the JSON below to copy it manually.');
    }
    this.copyTimer = setTimeout(() => this.copyMessage.set(''), 4500);
  }

  @HostListener('document:keydown.escape') public closeMenu(): void {
    this.mobileMenu.set(false);
  }

  public ngOnDestroy(): void {
    clearTimeout(this.timer);
    clearTimeout(this.copyTimer);
  }
}

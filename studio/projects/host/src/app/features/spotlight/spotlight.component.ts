import { HttpClient } from '@angular/common/http';
import {
  ChangeDetectorRef,
  Component,
  DestroyRef,
  ElementRef,
  HostListener,
  ViewChild,
  effect,
  inject,
} from '@angular/core';
import { NavigationEnd, Router } from '@angular/router';
import { Subscription } from 'rxjs';
import { AuthService, UiIcon, WorkflowNodeIcon, WorkspaceBridge } from '@runloom/studio-platform';
import {
  Item,
  Page,
  Row,
  kinds,
  link,
  parseQuery,
  projectId,
  recentRuns,
  results,
  runParams,
  visitKey,
} from './spotlight';

@Component({
  selector: 'runloom-spotlight',
  imports: [UiIcon, WorkflowNodeIcon],
  templateUrl: './spotlight.component.html',
  styleUrl: './spotlight.component.scss',
})
export class Spotlight {
  public readonly auth = inject(AuthService);
  private readonly bridge = inject(WorkspaceBridge);
  private readonly router = inject(Router);
  private readonly http = inject(HttpClient);
  private readonly cd = inject(ChangeDetectorRef);
  public readonly shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘ K' : 'Ctrl K';
  public readonly kinds = kinds;
  @ViewChild('panel', { static: true }) public panel!: ElementRef<HTMLDialogElement>;
  @ViewChild('field', { static: true }) public field!: ElementRef<HTMLInputElement>;
  private requests = new Subscription();
  private runsRequest?: Subscription;
  private timer?: ReturnType<typeof setTimeout>;
  private catalog: Item[] = [];
  private schedules: Item[] = [];
  private runs: Item[] = [];
  private scope = '';
  private recent: string[] = [];
  private expanded: Partial<Record<Item['type'], number>> = {};
  private navigated = false;
  public searches: string[] = [];
  public rows: Row[] = [];
  public query = '';
  public active = 0;
  public preview = false;
  public loading = false;
  public loadingRuns = false;
  public loadingSchedules = false;
  public next = '';
  public unavailable: string[] = [];
  public error = '';

  public constructor() {
    const nav = this.router.events.subscribe((e) => {
      if (e instanceof NavigationEnd && this.auth.team()) {
        const key = visitKey(e.urlAfterRedirects);
        if (key) this.remember('visits', key);
      }
    });
    effect(() => {
      const scope = this.storageKey();
      if (this.scope && scope !== this.scope) this.close();
    });
    inject(DestroyRef).onDestroy(() => {
      nav.unsubscribe();
      this.cancel();
    });
  }

  private storageKey() {
    return JSON.stringify([
      'runloom.spotlight',
      this.auth.profile()?.user.id,
      this.auth.organizationId(),
      this.auth.teamId(),
      this.auth.team()?.role,
    ]);
  }

  private history(group: string): string[] {
    try {
      const data = JSON.parse(sessionStorage.getItem(this.storageKey() + group) || '[]');
      if (Array.isArray(data)) return data.filter((v) => typeof v === 'string').slice(0, 8);
    } catch {
      /* Storage is optional. */
    }
    return [];
  }

  private remember(group: string, value: string) {
    const list = [value, ...this.history(group).filter((v) => v !== value)].slice(
      0,
      group === 'visits' ? 8 : 5,
    );
    try {
      sessionStorage.setItem(this.storageKey() + group, JSON.stringify(list));
    } catch {
      /* Private browsing. */
    }
  }

  public clear() {
    for (const group of ['visits', 'queries']) {
      try {
        sessionStorage.removeItem(this.storageKey() + group);
      } catch {
        /* Private browsing. */
      }
    }
    this.recent = [];
    this.searches = [];
    this.input('');
  }

  @HostListener('window:keydown', ['$event'])
  public shortcutKey(e: KeyboardEvent) {
    if (
      e.isComposing ||
      e.altKey ||
      e.shiftKey ||
      !(e.ctrlKey || e.metaKey) ||
      e.key.toLowerCase() !== 'k'
    )
      return;
    if (document.querySelector('dialog[open]:not(#spotlight)')) return;
    e.preventDefault();
    if (this.panel.nativeElement.open) this.close();
    else this.show();
  }

  public async changeTeam(id: string) {
    const query = this.query;
    this.close();
    await this.bridge.host?.selectTeam(id);
    if (this.auth.team() && this.panel.nativeElement.isConnected) this.show(query);
  }

  private request(params: Record<string, string | string[]>) {
    return this.http.get<Page>('/api/v1/studio/spotlight', {
      params,
      headers: { 'X-Runloom-Team': this.auth.teamId() },
    });
  }

  public show(query = '') {
    this.cancel();
    this.scope = this.storageKey();
    this.requests = new Subscription();
    this.catalog = [];
    this.schedules = [];
    this.runs = [];
    this.rows = [];
    this.unavailable = [];
    this.loading = this.loadingSchedules = true;
    this.searches = this.history('queries');
    this.recent = this.history('visits');
    this.panel.nativeElement.showModal();
    this.input(query);
    this.requests.add(
      this.request({ scope: 'catalog' }).subscribe({
        next: (data) => {
          this.catalog = data.items;
          this.unavailable.push(...(data.unavailable || []));
          this.loaded();
        },
        error: () => {
          this.unavailable.push('catalog');
          this.loaded();
        },
      }),
    );
    this.requests.add(
      this.request({ scope: 'schedules' }).subscribe({
        next: (data) => {
          this.schedules = data.items;
          this.loadingSchedules = false;
          this.rank();
        },
        error: () => {
          this.unavailable.push('schedules');
          this.loadingSchedules = false;
          this.rank();
        },
      }),
    );
  }

  private loaded() {
    this.loading = false;
    if (parseQuery(this.query).project) this.input(this.query);
    else this.rank();
  }

  private cancel() {
    this.requests.unsubscribe();
    this.runsRequest?.unsubscribe();
    clearTimeout(this.timer);
  }

  public close() {
    this.cancel();
    this.scope = '';
    this.panel.nativeElement.close();
    this.catalog = [];
    this.schedules = [];
    this.runs = [];
    this.rows = [];
    this.searches = [];
    this.recent = [];
    this.query = '';
    this.preview = false;
  }

  public input(value: string) {
    this.query = value;
    this.field.nativeElement.value = value;
    this.field.nativeElement.focus();
    this.expanded = {};
    this.navigated = false;
    this.preview = false;
    this.active = 0;
    this.runsRequest?.unsubscribe();
    clearTimeout(this.timer);
    this.runs = [];
    this.next = '';
    this.loadingRuns = false;
    this.unavailable = this.unavailable.filter((v) => v !== 'runs');
    const q = parseQuery(value);
    this.error = q.error || '';
    const project = projectId(this.catalog, q.project);
    if (q.project && !project && !this.loading)
      this.error = 'Choose an existing project name or ID.';
    this.rank();
    if (this.error || (q.type && q.type !== 'run') || (q.project && !project)) return;
    if (!value.trim() && !recentRuns(this.recent).length) return;
    this.loadingRuns = true;
    this.timer = setTimeout(() => this.more(), 180);
  }

  public more() {
    const q = parseQuery(this.query);
    this.loadingRuns = true;
    const params = this.query.trim()
      ? runParams(q, projectId(this.catalog, q.project) || '', this.next)
      : { scope: 'recent', workflow_id: recentRuns(this.recent) };
    this.runsRequest = this.request(params).subscribe({
      next: (data) => {
        this.runs.push(...data.items);
        this.next = data.next || '';
        this.loadingRuns = false;
        this.rank();
      },
      error: () => {
        this.unavailable.push('runs');
        this.loadingRuns = false;
        this.rank();
      },
    });
  }

  public expand(type: Item['type']) {
    this.expanded[type] =
      (this.expanded[type] ?? this.rows.filter((row) => row.item.type === type).length) + 40;
    this.rank();
    this.field.nativeElement.focus();
  }

  private rank() {
    const selected = this.navigated || this.preview ? this.rows[this.active]?.item : undefined;
    this.rows = results(
      [...this.catalog, ...this.schedules, ...this.runs],
      parseQuery(this.query),
      this.query.trim() ? undefined : this.recent,
      this.expanded,
    );
    this.active = Math.max(
      0,
      this.rows.findIndex((r) => r.item === selected),
    );
    this.cd.markForCheck();
  }

  public get hiddenRuns() {
    return this.rows.some((r) => r.item.type === 'run' && r.more);
  }

  public get tail() {
    const name = this.rows[this.active]?.item.name;
    return this.query && name?.toLowerCase().startsWith(this.query.toLowerCase())
      ? name.slice(this.query.length)
      : '';
  }

  public key(e: KeyboardEvent) {
    if (e.isComposing) return;
    if (e.key === 'Escape' && this.preview) {
      e.preventDefault();
      this.preview = false;
      return;
    }
    if (e.key === ' ' && !this.query && this.rows.length) {
      this.preview = !this.preview;
      e.preventDefault();
      return;
    }
    if (!this.rows.length) {
      if (!this.query && this.searches.length && (e.key === 'ArrowDown' || e.key === 'Enter')) {
        e.preventDefault();
        this.input(this.searches[0]);
      }
      return;
    }
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      this.active =
        (this.active + (e.key === 'ArrowDown' ? 1 : -1) + this.rows.length) % this.rows.length;
      this.navigated = true;
      this.panel.nativeElement
        .querySelector('#hit-' + this.active)
        ?.scrollIntoView({ block: 'nearest' });
    } else if (e.key === 'Enter') this.open(this.active, e.ctrlKey || e.metaKey);
    else if (e.key === 'Tab' && !e.shiftKey && this.tail) this.input(this.query + this.tail);
    else if (e.key === ' ' && (this.navigated || this.preview)) this.preview = !this.preview;
    else return;
    e.preventDefault();
  }

  public open(index: number, newTab = false) {
    const row = this.rows[index];
    if (!row || this.scope !== this.storageKey()) return;
    const url = link(row.item, this.auth.teamId());
    if (this.query.trim()) this.remember('queries', this.query.trim());
    this.close();
    if (newTab) {
      this.remember('visits', visitKey(url));
      const target = new URL(url, location.origin);
      target.searchParams.set('spotlight_team', this.auth.teamId());
      window.open(target.href, '_blank', 'noopener');
    } else void this.router.navigateByUrl(url, { onSameUrlNavigation: 'reload' });
  }
}

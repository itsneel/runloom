import { DatePipe } from '@angular/common';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Component, computed, DestroyRef, effect, inject, signal, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TableAction, AuthService, injectDialogs } from '@runloom/studio-platform';
import { firstValueFrom } from 'rxjs';

interface Connection {
  id: string;
  name: string;
  project?: string;
  client?: string;
  dedicated?: boolean;
  permissions: string[];
  expires: string;
}
interface EventRow {
  actor: string;
  action: string;
  target: string;
  created_at: string;
  connection?: string;
  outcome?: string;
  commit_id?: string;
}
interface Operation {
  actor: string;
  created_at: string;
  payload: {
    connection_name: string;
    action: string;
    target: string;
    outcome: string;
    commit_id?: string;
  };
}
interface Policy {
  enabled: boolean;
  connections: Connection[];
  permissions: string[];
  events: EventRow[];
}
interface Account {
  client_id: string;
  name: string;
  status: string;
  scopes: string[];
}
type Tab = 'My connections' | 'Service accounts' | 'Audit activity';
const base = '/api/v1/studio/mcp/access/';

@Component({
  selector: 'runloom-mcp',
  imports: [TableAction, FormsModule, DatePipe, RouterLink],
  templateUrl: './mcp.component.html',
  styleUrl: './mcp.component.scss',
})
export class McpComponent {
  public readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly dialogs = injectDialogs();
  private generation = 0;
  private copyTimer?: ReturnType<typeof setTimeout>;
  public readonly copyStatus = signal<'copied' | 'manual' | ''>('');
  public readonly endpoint = new URL('/api/v1/mcp', location.origin).href;
  public readonly policy = signal<Policy | null>(null);
  public readonly permissionGroups = computed(() => {
    const groups = new Map<string, { scope: string; action: string }[]>();
    for (const scope of this.policy()?.permissions ?? []) {
      const [resource, action] = scope.split(':', 2);
      const permissions = groups.get(resource) ?? [];
      permissions.push({ scope, action: action ?? scope });
      groups.set(resource, permissions);
    }
    return Array.from(groups, ([resource, permissions]) => ({ resource, permissions }));
  });
  public readonly activity = signal<EventRow[]>([]);
  public readonly projects = signal<{ id: string; name: string }[]>([]);
  public readonly accounts = signal<Account[]>([]);
  public readonly busy = signal(false);
  public readonly error = signal('');
  public readonly token = signal('');
  public readonly tab = signal<Tab>('My connections');
  public name = '';
  public days = 30;
  public project = '';
  public client = '';
  public selected = new Set<string>();
  public filter = '';
  public day = '';

  public constructor() {
    effect(() => {
      const team = this.auth.teamId(),
        org = this.auth.organization()?.id;
      const admin = this.auth.teamAdmin(),
        editor = this.auth.canEdit();
      untracked(() => {
        this.generation++;
        this.policy.set(null);
        this.activity.set([]);
        this.projects.set([]);
        this.accounts.set([]);
        this.token.set('');
        this.error.set('');
        this.busy.set(false);
        this.switchTab('My connections');
        if (team && org && editor) void this.refresh(team, org, admin);
      });
    });
    inject(DestroyRef).onDestroy(() => {
      clearTimeout(this.copyTimer);
      this.generation++;
      this.token.set('');
    });
  }

  public async copyEndpoint(): Promise<void> {
    clearTimeout(this.copyTimer);
    try {
      await navigator.clipboard.writeText(this.endpoint);
      this.copyStatus.set('copied');
      this.copyTimer = setTimeout(() => this.copyStatus.set(''), 2000);
    } catch {
      this.copyStatus.set('manual');
    }
  }

  public switchTab(tab: Tab) {
    this.tab.set(tab);
    this.name = this.project = this.client = '';
    this.selected = new Set();
  }

  public selectAll(permissions: string[], checked: boolean) {
    this.selected = new Set(checked ? permissions : []);
  }

  private request<T>(team: string, method: string, url: string, body?: unknown) {
    return firstValueFrom(
      this.http.request<T>(method, url, { body, headers: { 'X-Runloom-Team': team } }),
    );
  }

  public async refresh(
    team = this.auth.teamId(),
    org = this.auth.organization()?.id,
    admin = this.auth.teamAdmin(),
  ) {
    if (!org) return;
    const generation = ++this.generation;
    this.busy.set(true);
    this.error.set('');
    try {
      const [policy, projects, accounts, operations] = await Promise.all([
        this.request<Policy>(team, 'GET', base + 'status'),
        this.request<{ id: string; name: string }[]>(team, 'GET', '/api/v1/studio/projects'),
        admin
          ? this.request<Account[]>(
              team,
              'GET',
              '/api/v1/studio/orgs/' +
                encodeURIComponent(org) +
                '/teams/' +
                encodeURIComponent(team) +
                '/service-accounts',
            )
          : [],
        this.request<Operation[]>(team, 'GET', '/api/v1/studio/mcp/activity'),
      ]);
      if (generation !== this.generation) return;
      this.policy.set(policy);
      this.projects.set(projects);
      this.accounts.set(
        accounts.filter(
          (a) => a.status === 'active' && a.scopes.length === 1 && a.scopes[0] === 'mcp:access',
        ),
      );
      this.activity.set(
        [
          ...policy.events,
          ...operations.map((e) => ({
            ...e.payload,
            actor: e.actor,
            created_at: e.created_at,
            connection: e.payload.connection_name,
          })),
        ].sort((a, b) => b.created_at.localeCompare(a.created_at)),
      );
    } catch (e) {
      if (generation === this.generation) this.report(e);
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }

  private report(error: unknown) {
    this.error.set(
      error instanceof HttpErrorResponse ? error.error?.detail || error.message : String(error),
    );
  }

  private async change(method: string, path: string, body?: unknown) {
    if (this.busy()) return;
    const generation = this.generation,
      team = this.auth.teamId();
    this.busy.set(true);
    this.error.set('');
    try {
      const result = await this.request<{ token?: string } | null>(team, method, base + path, body);
      if (generation !== this.generation || team !== this.auth.teamId()) return;
      if (result?.token) this.token.set(result.token);
      if (method === 'POST') this.switchTab(this.tab());
      await this.refresh();
    } catch (e) {
      if (generation === this.generation) this.report(e);
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }

  public async toggle() {
    const enabled = !this.policy()?.enabled,
      generation = this.generation;
    if (
      !enabled &&
      !(await this.dialogs.confirm('Revoke all your MCP tokens for this team?', {
        title: 'Disable personal MCP access?',
        confirmText: 'Disable',
        danger: true,
      }))
    )
      return;
    if (generation !== this.generation) return;
    this.token.set('');
    await this.change('PUT', 'enabled', { enabled });
  }

  public create() {
    return this.change('POST', 'connections', {
      name: this.name.trim(),
      days: this.days,
      project: this.project,
      client: this.tab() === 'Service accounts' ? this.client : '',
      permissions: [...this.selected],
    });
  }

  public async revoke(c: Connection) {
    const generation = this.generation;
    if (
      !(await this.dialogs.confirm('Clients using this connection will lose access.', {
        title: 'Revoke ' + c.name + '?',
        confirmText: 'Revoke',
        danger: true,
      })) ||
      generation !== this.generation
    )
      return;
    this.token.set('');
    await this.change('DELETE', 'connections/' + encodeURIComponent(c.id));
  }

  public visibleConnections() {
    return (
      this.policy()?.connections.filter(
        (c) => !!c.client === (this.tab() === 'Service accounts'),
      ) || []
    );
  }

  public projectName(id?: string) {
    return id ? this.projects().find((p) => p.id === id)?.name || id : 'All team projects';
  }

  public shownEvents() {
    const text = this.filter.trim().toLowerCase();
    return this.activity().filter(
      (e) =>
        (!this.day || new Date(e.created_at).toLocaleDateString('en-CA') === this.day) &&
        [e.actor, e.action, e.connection, e.target, e.outcome].some((v) =>
          v?.toLowerCase().includes(text),
        ),
    );
  }
}

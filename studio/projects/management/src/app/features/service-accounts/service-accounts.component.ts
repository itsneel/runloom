import { SpotlightTarget } from '../../shared/spotlight-target';
import { CopyValue } from '../../shared/components/copy-value/copy-value.component';
import {
  CredentialUsage,
  CredentialUsageComponent,
} from '../../shared/components/credential-usage/credential-usage.component';
import { FieldValidation } from '../../shared/forms/field-validation.directive';
import { injectDialogs } from '@runloom/studio-platform';
import { CommonModule } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import {
  ChangeDetectorRef,
  Component,
  HostListener,
  Input,
  OnChanges,
  OnInit,
  signal,
  OnDestroy,
  inject,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import { AuthService } from '@runloom/studio-platform';
import { Notice } from '@runloom/studio-platform';

interface Grant {
  definition_id: string;
  versions: number[];
}
interface Policy {
  all_workflows: boolean;
  allow_draft_runs: boolean;
  name: string;
  scopes: string[];
  grants: Grant[];
  requests_per_minute: number;
  max_concurrent_runs: number;
}
interface Account extends Policy {
  client_id: string;
  status: string;
  operation_at?: string;
  created_at: string;
}
interface Credentials {
  client_id: string;
  client_secret: string;
}

@Component({
  selector: 'runloom-service-accounts',
  imports: [
    SpotlightTarget,
    CopyValue,
    CredentialUsageComponent,
    FieldValidation,
    CommonModule,
    FormsModule,
    Notice,
  ],
  templateUrl: './service-accounts.component.html',
  styleUrls: ['../../shared/styles/management-forms.scss', './service-accounts.component.scss'],
})
export class ServiceAccounts implements OnInit, OnChanges, OnDestroy {
  @Input({ required: true }) public teamId = '';
  @Input({ required: true }) public orgId = '';
  private readonly dialogs = injectDialogs();
  private readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly cd = inject(ChangeDetectorRef);
  private generation = 0;
  public accounts: Account[] = [];
  public usage?: CredentialUsage;
  public definitions: {
    id: string;
    name: string;
    latest_version: number;
    published_versions: number[];
    published_kind: string;
    has_draft: boolean;
    draft_kind?: string;
  }[] = [];
  public scopes = [
    'workflows:read',
    'runs:start',
    'runs:read',
    'runs:cancel',
    'runs:callback',
    'runs:signal',
  ];
  public policy: Policy = this.emptyPolicy();
  public editing = '';
  public credentials?: Credentials;
  public busy = false;
  public error = '';
  public notice = '';

  public readonly consumerApiUrl = signal('');
  public readonly endpointStatus = signal('');

  public async ngOnInit(): Promise<void> {
    try {
      const response = await fetch('/consumer-api.json', {
        cache: 'no-store',
        credentials: 'omit',
      });
      if (!response.ok) throw new Error();
      const { baseUrl } = await response.json();
      if (typeof baseUrl !== 'string' || !baseUrl) throw new Error();
      const url = new URL(baseUrl, location.origin);
      if (
        !['http:', 'https:'].includes(url.protocol) ||
        url.username ||
        url.password ||
        url.pathname !== '/api/v1' ||
        url.search ||
        url.hash
      )
        throw new Error();
      this.consumerApiUrl.set(url.href);
    } catch {
      this.endpointStatus.set('Could not load the consumer API URL. Reload the page to retry.');
    }
  }

  private emptyPolicy(): Policy {
    return {
      name: '',
      all_workflows: false,
      allow_draft_runs: false,
      scopes:
        new URLSearchParams(location.search).get('purpose') === 'mcp'
          ? ['mcp:access']
          : ['workflows:read', 'runs:start', 'runs:read'],
      grants: [],
      requests_per_minute: 60,
      max_concurrent_runs: 5,
    };
  }

  private path(): string {
    return `/api/v1/studio/orgs/${encodeURIComponent(this.orgId)}/teams/${encodeURIComponent(this.teamId)}/service-accounts`;
  }

  public ngOnChanges(): void {
    this.dialogs.cancel();
    this.credentials = undefined;
    this.reset();
    void this.load();
  }

  public ngOnDestroy(): void {
    this.generation++;
    this.credentials = undefined;
  }
  private confirmedExit?: Credentials;

  public async confirmDiscard(): Promise<boolean> {
    const credentials = this.credentials,
      generation = this.generation;
    if (!credentials) return true;
    const accepted = await this.dialogs.confirm(
      'This client secret is visible only once. Save it somewhere secure before leaving; it cannot be retrieved later.',
      {
        title: 'Leave one-time credentials?',
        confirmText: 'Leave anyway',
        cancelText: 'Stay and copy',
        danger: true,
      },
    );
    return accepted && generation === this.generation && credentials === this.credentials;
  }

  public async withConfirmedExit(work: () => Promise<void>): Promise<void> {
    this.confirmedExit = this.credentials;
    try {
      await work();
    } finally {
      this.confirmedExit = undefined;
    }
  }

  @HostListener('window:beforeunload', ['$event']) public warnSecret(
    event: BeforeUnloadEvent,
  ): void {
    const confirmed = this.confirmedExit;
    this.confirmedExit = undefined;
    if (this.credentials && this.credentials !== confirmed) {
      event.preventDefault();
      event.returnValue = '';
    }
  }

  public async load(): Promise<void> {
    const generation = ++this.generation;
    this.busy = true;
    this.error = '';
    this.accounts = [];
    this.usage = undefined;
    this.definitions = [];
    try {
      const [accounts, definitions] = await Promise.all([
        this.auth.request<Account[] | { items: Account[]; usage: CredentialUsage }>(
          this.path() + '?include_usage=true',
        ),
        firstValueFrom(
          this.http.get<typeof this.definitions>('/api/v1/studio/definitions', {
            headers: { 'X-Runloom-Team': this.teamId },
          }),
        ),
      ]);
      if (generation !== this.generation) return;
      this.accounts = Array.isArray(accounts) ? accounts : accounts.items;
      this.usage = Array.isArray(accounts) ? undefined : accounts.usage;
      this.definitions = definitions;
    } catch (error) {
      if (generation === this.generation) this.error = this.message(error);
    } finally {
      if (generation === this.generation) {
        this.busy = false;
        this.cd.markForCheck();
      }
    }
  }

  public get mcpOnly(): boolean {
    return this.policy.scopes.length === 1 && this.policy.scopes[0] === 'mcp:access';
  }

  public mixed(account: Account): boolean {
    return account.scopes.includes('mcp:access') && account.scopes.length !== 1;
  }

  public changeType(type: string): void {
    if (this.editing) return;
    this.policy.scopes =
      type === 'mcp' ? ['mcp:access'] : ['workflows:read', 'runs:start', 'runs:read'];
    this.policy.all_workflows = false;
    this.policy.allow_draft_runs = false;
    this.policy.grants = [];
  }

  public toggleScope(scope: string, checked: boolean): void {
    if (this.editing || this.mcpOnly || !this.scopes.includes(scope)) return;
    this.policy.scopes = checked
      ? [...this.policy.scopes, scope]
      : this.policy.scopes.filter((s) => s !== scope);
  }

  public get eligibleDefinitions() {
    return this.definitions.filter(
      (d) =>
        (d.latest_version > 0 && d.published_kind !== 'child') ||
        (this.policy.allow_draft_runs && d.has_draft && d.draft_kind !== 'child'),
    );
  }

  public setDraftAccess(enabled: boolean): void {
    this.policy.allow_draft_runs = enabled;
    if (!enabled) {
      for (const grant of this.policy.grants) {
        grant.versions = grant.versions.filter((version) => version > 0);
        if (!this.eligibleDefinitions.some((d) => d.id === grant.definition_id))
          grant.definition_id = '';
      }
    }
  }

  public addGrant(): void {
    this.policy.grants.push({
      definition_id: '',
      versions: [],
    });
  }

  public selectDefinition(grant: Grant, id: string): void {
    grant.definition_id = id;
    const definition = this.definitions.find((d) => d.id === id);
    grant.versions = definition
      ? [definition.published_kind === 'child' ? 0 : definition.latest_version || 0]
      : [];
  }

  public availableVersions(grant: Grant): number[] {
    const definition = this.definitions.find((d) => d.id === grant.definition_id);
    const drafts =
      this.policy.allow_draft_runs && definition?.has_draft && definition.draft_kind !== 'child'
        ? [0]
        : [];
    const published =
      definition?.published_kind === 'child' ? [] : definition?.published_versions || [];
    return [...new Set([...drafts, ...published, ...grant.versions])].sort((a, b) => b - a);
  }

  public toggleVersion(grant: Grant, version: number, checked: boolean): void {
    grant.versions = checked
      ? [...grant.versions, version].sort((a, b) => a - b)
      : grant.versions.filter((v) => v !== version);
  }

  public edit(account: Account): void {
    if (this.credentials) return;
    this.editing = account.client_id;
    const { name, scopes, grants, requests_per_minute, max_concurrent_runs } = account;
    this.policy = structuredClone({
      name,
      scopes,
      grants: grants ?? [],
      allow_draft_runs: account.allow_draft_runs === true,
      all_workflows: account.all_workflows === true,
      requests_per_minute,
      max_concurrent_runs,
    });
  }

  public reset(): void {
    this.editing = '';
    this.policy = this.emptyPolicy();
  }

  public async save(): Promise<void> {
    if (this.busy || this.credentials) return;
    const body = {
      ...this.policy,
      grants: this.policy.all_workflows
        ? []
        : this.policy.grants.map((g) => ({
            definition_id: g.definition_id,
            versions: g.versions,
          })),
    };
    await this.mutate(this.editing ? `/${this.editing}` : '', body, this.editing ? 'PUT' : 'POST');
  }

  public async rotate(account: Account): Promise<void> {
    if (this.busy || this.credentials) return;
    const generation = this.generation;
    if (
      !(await this.dialogs.confirm(
        'Rotate this secret? Existing credentials and access tokens stop working in Runloom.',
        { title: 'Rotate client secret?', confirmText: 'Rotate secret', danger: true },
      ))
    )
      return;
    if (generation !== this.generation) return;
    await this.mutate(`/${account.client_id}/rotate`, {});
  }

  public canRevoke(account: Account): boolean {
    return !['revoked', 'revoking', 'cleanup_failed'].includes(account.status);
  }

  public canRetryCleanup(account: Account): boolean {
    return (
      account.status === 'cleanup_failed' ||
      (account.status === 'revoking' &&
        Date.now() - Date.parse(account.operation_at || '') >= 60_000)
    );
  }

  public async retryCleanup(account: Account): Promise<void> {
    if (this.canRetryCleanup(account)) await this.mutate(`/${account.client_id}/retry-cleanup`, {});
  }

  public async revoke(account: Account): Promise<void> {
    if (this.busy || this.credentials || !this.canRevoke(account)) return;
    const generation = this.generation;
    if (
      !(await this.dialogs.confirm(
        'Revoke this service account? New API requests will be blocked; existing workflows continue.',
        { title: 'Revoke service account?', confirmText: 'Revoke account', danger: true },
      ))
    )
      return;
    if (generation !== this.generation) return;
    await this.mutate(`/${account.client_id}/revoke`, {});
  }

  public dismissSecret(): void {
    this.credentials = undefined;
  }

  private async mutate(suffix: string, body: unknown, method = 'POST'): Promise<void> {
    if (this.busy || this.credentials) return;
    const generation = this.generation,
      path = this.path();
    this.busy = true;
    this.error = '';
    this.notice = '';
    try {
      const result = await this.auth.request<Credentials & { provider_disabled?: boolean }>(
        path + suffix,
        body,
        method,
      );
      if (generation !== this.generation) return;
      this.reset();
      await this.load();
      if (path !== this.path() || generation + 1 !== this.generation) return;
      if (result.client_secret)
        this.credentials = { client_id: result.client_id, client_secret: result.client_secret };
      this.notice =
        result.provider_disabled === false
          ? 'Revoked in Runloom. Keycloak disable failed; choose Retry Keycloak cleanup to finish.'
          : 'Service account updated.';
    } catch (error) {
      if (generation === this.generation) this.error = this.message(error);
    } finally {
      if (path === this.path()) {
        this.busy = false;
        this.cd.markForCheck();
      }
    }
  }

  private message(error: unknown): string {
    return (error as { message?: string })?.message || 'Service account request failed.';
  }
}

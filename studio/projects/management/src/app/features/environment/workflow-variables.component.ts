import { SpotlightTarget } from '../../shared/spotlight-target';
import { FieldValidation } from '../../shared/forms/field-validation.directive';
import {
  Component,
  Input,
  OnChanges,
  OnDestroy,
  inject,
  signal,
  computed,
  ViewChild,
  ElementRef,
} from '@angular/core';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import { TableAction, AuthService, injectDialogs, UiIcon } from '@runloom/studio-platform';

// Only whole string values that can supply an HTTPS DNS origin are eligible.
function privateHost(value: unknown): string {
  if (typeof value !== 'string' || !/^https:\/\//i.test(value) || /[\s\\#]/.test(value)) return '';
  try {
    const url = new URL(value);
    const authority = value.slice(8).split(/[/?]/, 1)[0].toLowerCase();
    if (authority !== url.hostname && authority !== url.hostname + ':443') return '';
    if (
      url.username ||
      url.password ||
      url.port ||
      url.hostname.length > 253 ||
      /^\d+\.\d+\.\d+\.\d+$/.test(url.hostname) ||
      !/^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(
        url.hostname,
      )
    )
      return '';
    return url.hostname;
  } catch {
    return '';
  }
}

@Component({
  selector: 'runloom-workflow-variables',
  imports: [SpotlightTarget, FieldValidation, TableAction, FormsModule, UiIcon],
  templateUrl: './workflow-variables.component.html',
  styleUrls: ['../../shared/styles/management-forms.scss', './workflow-variables.component.scss'],
})
export class WorkflowVariables implements OnChanges, OnDestroy {
  @Input() public teamId = '';
  public readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly dialogs = injectDialogs();
  private readonly endpoint = '/api/v1/studio/environment';
  private generation = 0;
  public readonly variables = signal<Record<string, unknown>>({});
  public readonly privateHosts = signal<Record<string, string>>({});
  public readonly supportsPrivateAccess = signal(false);
  public readonly rows = computed(() => {
    const variables = this.variables();
    return Object.keys(variables)
      .sort()
      .map((name) => {
        const value = variables[name];
        const type = value === null ? 'null' : Array.isArray(value) ? 'array' : typeof value;
        return {
          name,
          host: privateHost(value),
          type,
          display: typeof value === 'string' ? value || '""' : JSON.stringify(value, null, 2),
        };
      });
  });
  @ViewChild('editor') private editor?: ElementRef<HTMLDialogElement>;
  public readonly busy = signal(false);
  public readonly loaded = signal(false);
  public readonly message = signal('');
  public selected = '';
  public name = '';
  public format: 'text' | 'json' = 'text';
  public value = '';

  public ngOnChanges(): void {
    this.generation++;
    this.variables.set({});
    this.privateHosts.set({});
    this.supportsPrivateAccess.set(false);
    this.editor?.nativeElement.close();
    this.message.set('');
    this.loaded.set(false);
    if (this.teamId) void this.load();
  }

  public ngOnDestroy(): void {
    this.generation++;
  }

  private get options() {
    return { headers: { 'X-Runloom-Team': this.teamId } };
  }

  private async load(): Promise<void> {
    const generation = this.generation;
    this.busy.set(true);
    this.message.set('');
    try {
      const data = await firstValueFrom(
        this.http.get<Record<string, unknown>>(
          this.endpoint + '?include_private_access=true',
          this.options,
        ),
      );
      if (generation === this.generation) {
        const settings = data as {
          values?: Record<string, unknown>;
          private_http_hosts?: Record<string, string>;
        };
        const supported =
          data['$version'] === 1 &&
          settings.values != null &&
          typeof settings.values === 'object' &&
          settings.private_http_hosts != null &&
          typeof settings.private_http_hosts === 'object';
        this.supportsPrivateAccess.set(supported);
        this.variables.set(supported ? settings.values! : data);
        this.privateHosts.set(supported ? settings.private_http_hosts! : {});
        this.loaded.set(true);
      }
    } catch (error) {
      if (generation === this.generation) this.message.set(this.errorMessage(error));
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }

  public async togglePrivate(name: string, host: string): Promise<void> {
    if (!this.auth.teamAdmin() || this.busy() || !host || !this.supportsPrivateAccess()) return;
    const generation = this.generation;
    const enabled = this.privateHosts()[name] !== host;
    this.busy.set(true);
    this.message.set('');
    try {
      await firstValueFrom(
        this.http.put(
          this.endpoint + '/' + encodeURIComponent(name) + '/private-access',
          { host, enabled },
          this.options,
        ),
      );
      if (generation === this.generation) {
        const next = { ...this.privateHosts() };
        if (enabled) next[name] = host;
        else delete next[name];
        this.privateHosts.set(next);
        this.message.set(
          'Private access ' + (enabled ? 'enabled' : 'disabled') + ' for ' + name + '.',
        );
      }
    } catch (error) {
      if (generation === this.generation) {
        if (error instanceof HttpErrorResponse && error.status === 409) await this.load();
        if (generation === this.generation) this.message.set(this.errorMessage(error));
      }
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }

  public retry(): void {
    void this.load();
  }

  public openEditor(name: string): void {
    if (!this.auth.canEdit() || (name && !this.auth.teamAdmin())) return;
    this.selected = name;
    this.name = name;
    const value = name ? this.variables()[name] : '';
    this.format = typeof value === 'string' ? 'text' : 'json';
    this.value = typeof value === 'string' ? value : JSON.stringify(value, null, 2);
    this.message.set('');
    this.editor?.nativeElement.showModal();
  }

  public get duplicateName(): boolean {
    return !this.selected && Object.prototype.hasOwnProperty.call(this.variables(), this.name);
  }

  public get jsonError(): string | null {
    if (this.format !== 'json') return null;
    try {
      JSON.parse(this.value);
      return null;
    } catch {
      return 'Enter valid JSON.';
    }
  }

  public async save(): Promise<void> {
    if (
      this.busy() ||
      !this.loaded() ||
      !this.auth.canEdit() ||
      (this.selected && !this.auth.teamAdmin())
    )
      return;
    if (!/^[A-Za-z_][A-Za-z0-9_]{0,63}$/.test(this.name)) {
      this.message.set(
        'Enter a name of 1–64 letters, digits or underscores, starting with a letter or underscore.',
      );
      return;
    }
    if (this.duplicateName) {
      this.message.set('This variable name already exists.');
      return;
    }
    let value: unknown = this.value;
    if (this.format === 'json') {
      try {
        value = JSON.parse(this.value);
      } catch {
        this.message.set('Enter a valid JSON value.');
        return;
      }
    }
    await this.change(this.name, { value });
  }

  public async remove(): Promise<void> {
    const generation = this.generation,
      name = this.selected;
    if (!name || this.busy() || !this.auth.teamAdmin()) return;
    if (
      !(await this.dialogs.confirm(
        'Delete this team variable? A workflow draft or published version that uses it will prevent deletion.',
        { title: 'Delete ' + name + '?', confirmText: 'Delete variable', danger: true },
      ))
    )
      return;
    if (generation === this.generation && this.selected === name && !this.busy())
      await this.change(name);
  }

  private async change(name: string, body?: { value: unknown }): Promise<void> {
    const generation = this.generation,
      url = this.endpoint + '/' + encodeURIComponent(name);
    this.busy.set(true);
    try {
      await firstValueFrom(
        body ? this.http.put(url, body, this.options) : this.http.delete(url, this.options),
      );
      if (generation !== this.generation) return;
      const next = { ...this.variables(), [name]: body?.value };
      if (!body) delete next[name];
      this.variables.set(next);
      if (this.privateHosts()[name] && this.privateHosts()[name] !== privateHost(body?.value)) {
        const hosts = { ...this.privateHosts() };
        delete hosts[name];
        this.privateHosts.set(hosts);
      }
      this.editor?.nativeElement.close();
      this.message.set(body ? 'Variable saved.' : 'Variable deleted.');
    } catch (error) {
      if (generation === this.generation) this.message.set(this.errorMessage(error));
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }

  private errorMessage(error: unknown): string {
    return error instanceof HttpErrorResponse && typeof error.error?.detail === 'string'
      ? error.error.detail
      : 'Could not access team variables. Try again.';
  }
}

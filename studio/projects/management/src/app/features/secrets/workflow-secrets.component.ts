import { SpotlightTarget } from '../../shared/spotlight-target';
import {
  CredentialUsage,
  CredentialUsageComponent,
} from '../../shared/components/credential-usage/credential-usage.component';
import { injectDialogs } from '@runloom/studio-platform';
import { CommonModule } from '@angular/common';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import {
  ChangeDetectorRef,
  ElementRef,
  Component,
  HostListener,
  Input,
  OnChanges,
  OnDestroy,
  ViewChild,
  inject,
} from '@angular/core';
import { FormsModule, NgForm } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import { AuthService } from '@runloom/studio-platform';
import { Notice, TableAction, UiIcon } from '@runloom/studio-platform';
import { secretNameError, secretValueError } from './secret-validation';

@Component({
  selector: 'runloom-workflow-secrets',
  imports: [
    SpotlightTarget,
    CredentialUsageComponent,
    CommonModule,
    FormsModule,
    Notice,
    UiIcon,
    TableAction,
  ],
  styleUrls: [
    '../../shared/styles/management-forms.scss',
    './workflow-secrets.component.scss',
    '../../shared/styles/credential-dialog.scss',
  ],
  templateUrl: './workflow-secrets.component.html',
})
export class WorkflowSecrets implements OnChanges, OnDestroy {
  @ViewChild('editor') private editor?: ElementRef<HTMLDialogElement>;
  @ViewChild('secretForm') private form?: NgForm;
  public selected = '';
  @Input() public teamId = '';
  @Input() public orgId = '';
  private readonly dialogs = injectDialogs();
  public readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly root = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly cd = inject(ChangeDetectorRef);
  private generation = 0;
  private confirmedExit?: () => boolean;
  public name = '';
  public value = '';
  public message = '';
  public configured = false;
  public busy = false;
  public loaded = false;
  public usage?: CredentialUsage;
  public messageError = false;
  public items: Array<{ name: string; updated_at: string }> = [];

  public get nameError(): string {
    const invalid = secretNameError(this.name);
    if (!invalid && !this.selected && this.items.some((item) => item.name === this.name)) {
      return this.auth.teamAdmin()
        ? 'This name is already in use. Edit the saved secret to replace its value.'
        : 'This name is already in use. Only a team administrator can replace a secret.';
    }
    return invalid;
  }

  public get valueError(): string {
    return secretValueError(this.value);
  }

  public get dirty(): boolean {
    return this.name !== this.selected || !!this.value || this.busy;
  }

  private unchanged(): () => boolean {
    const { generation, name, value, busy } = this;
    return () =>
      generation === this.generation &&
      name === this.name &&
      value === this.value &&
      busy === this.busy;
  }

  public async confirmDiscard(): Promise<boolean> {
    if (!this.dirty) return true;
    const unchanged = this.unchanged();
    return (
      (await this.dialogs.confirm('Discard unsaved workflow secret changes?', {
        title: 'Discard secret changes?',
        confirmText: 'Discard changes',
        cancelText: 'Keep editing',
        danger: true,
      })) && unchanged()
    );
  }

  public async withConfirmedExit(work: () => Promise<void>): Promise<void> {
    this.confirmedExit = this.unchanged();
    try {
      await work();
    } finally {
      this.confirmedExit = undefined;
    }
  }

  @HostListener('window:beforeunload', ['$event']) public beforeUnload(
    event: BeforeUnloadEvent,
  ): void {
    const confirmed = this.confirmedExit;
    this.confirmedExit = undefined;
    if (confirmed?.()) return;
    if (this.dirty) {
      event.preventDefault();
      event.returnValue = '';
    }
  }

  public openEditor(name = '') {
    if (this.busy || !this.configured || !this.auth.canEdit() || (name && !this.auth.teamAdmin()))
      return;
    this.selected = name;
    this.name = name;
    this.value = '';
    this.message = '';
    this.form?.resetForm({ 'secret-name': name, 'secret-value': '' });
    this.editor?.nativeElement.showModal();
    this.editor?.nativeElement
      .querySelector<HTMLInputElement>(name ? '[name="secret-value"]' : '[name="secret-name"]')
      ?.focus();
  }

  public async dismiss() {
    if (this.busy || !(await this.confirmDiscard())) return;
    this.closeEditor();
    this.message = '';
  }

  private closeEditor() {
    this.editor?.nativeElement.close();
    this.selected = '';
    this.name = '';
    this.value = '';
    this.form?.resetForm({ 'secret-name': '', 'secret-value': '' });
  }

  public ngOnChanges(): void {
    this.dialogs.cancel();
    this.generation++;
    this.closeEditor();
    this.items = [];
    this.message = '';
    this.busy = false;
    this.configured = false;
    this.usage = undefined;
    this.loaded = false;
    void this.load();
  }

  public ngOnDestroy(): void {
    this.generation++;
    this.value = '';
  }

  private get endpoint(): string {
    return `/api/v1/studio/orgs/${encodeURIComponent(this.orgId)}/teams/${encodeURIComponent(this.teamId)}/secrets`;
  }

  private async load(): Promise<void> {
    if (!this.orgId || !this.teamId) return;
    const generation = this.generation;
    try {
      const result = await firstValueFrom(
        this.http.get<{
          usage?: CredentialUsage;
          configured: boolean;
          items: Array<{ name: string; updated_at: string }>;
        }>(this.endpoint),
      );
      if (generation !== this.generation) return;
      this.items = Array.isArray(result.items) ? result.items : [];
      this.usage = result.usage;
      this.configured = result.configured === true;
      this.loaded = true;
    } catch {
      if (generation === this.generation) {
        this.messageError = true;
        this.message = 'Unable to load workflow secrets.';
      }
    } finally {
      this.cd.markForCheck();
    }
  }

  public async save(form?: NgForm): Promise<void> {
    if (this.busy || !this.configured || !this.auth.canEdit()) return;
    if (this.nameError || this.valueError) {
      form?.form.markAllAsTouched();
      this.cd.detectChanges();
      this.root.nativeElement.querySelector<HTMLElement>('input[aria-invalid="true"]')?.focus();
      return;
    }
    const generation = this.generation;
    if (
      this.items.some((s) => s.name === this.name) &&
      !(await this.dialogs.confirm(
        'Replace this secret? Future activity attempts will use the new value.',
        { title: 'Replace workflow secret?', confirmText: 'Replace secret', danger: true },
      ))
    )
      return;
    if (generation !== this.generation || this.busy) return;
    this.busy = true;
    const request = { value: this.value };
    this.value = '';
    try {
      await firstValueFrom(
        this.http.put(`${this.endpoint}/${encodeURIComponent(this.name)}`, request),
      );
      if (generation !== this.generation) return;
      this.closeEditor();
      this.messageError = false;
      this.message = 'Secret saved. Its value cannot be retrieved.';
      await this.load();
    } catch (error) {
      if (generation === this.generation) {
        this.messageError = true;
        this.message = this.saveError(error);
      }
    } finally {
      request.value = '';
      if (generation === this.generation) this.busy = false;
      this.cd.markForCheck();
    }
  }

  private saveError(error: unknown): string {
    // Never echo a server/proxy response body: it may contain the submitted credential.
    const status = error instanceof HttpErrorResponse ? error.status : 0;
    const reason =
      status === 503
        ? 'Secret storage is not configured. An operator must mount the same encryption key on the API and worker.'
        : status === 403
          ? 'Creating a secret requires editor access. Replacing an existing secret requires admin access.'
          : status === 401
            ? 'Your session has expired. Sign in again.'
            : status === 400
              ? 'The request was rejected. Check the secret name and value; the secret directory may also be full.'
              : status === 0
                ? 'Could not reach the server. Check your connection.'
                : 'The server could not save the secret. Try again or contact your operator.';
    return `${reason} Re-enter the value to retry.`;
  }

  public async remove(name: string): Promise<void> {
    if (this.busy || !this.auth.teamAdmin()) return;
    const generation = this.generation;
    if (
      !(await this.dialogs.confirm(
        'Delete this team secret? A workflow draft or published version that uses it will prevent deletion.',
        {
          title: 'Delete workflow secret?',
          confirmText: 'Delete secret',
          danger: true,
        },
      ))
    )
      return;
    if (generation !== this.generation || this.busy) return;
    this.busy = true;
    try {
      await firstValueFrom(this.http.delete(`${this.endpoint}/${encodeURIComponent(name)}`));
      if (generation === this.generation) await this.load();
    } catch (error) {
      if (generation === this.generation) {
        this.messageError = true;
        this.message = 'Unable to delete secret.';
        if (error instanceof HttpErrorResponse && error.status === 409) {
          const { workflow_id: id, version } = error.error ?? {};
          this.message =
            typeof id === 'string' &&
            /^[a-z][a-z0-9-]{0,63}$/.test(id) &&
            Number.isSafeInteger(version) &&
            version >= 0
              ? `Workflow ${id} uses this secret in its ${version === 0 ? 'draft' : 'published version ' + version}.`
              : 'Workflow configuration is being changed. Retry shortly.';
        }
      }
    } finally {
      if (generation === this.generation) this.busy = false;
      this.cd.markForCheck();
    }
  }
}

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

@Component({
  selector: 'runloom-workflow-variables',
  imports: [FieldValidation, TableAction, FormsModule, UiIcon],
  templateUrl: './workflow-variables.component.html',
  styleUrls: ['../../shared/styles/management-forms.scss', './workflow-variables.component.scss'],
})
export class WorkflowVariables implements OnChanges, OnDestroy {
  @Input() teamId = '';
  readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly dialogs = injectDialogs();
  private readonly endpoint = '/api/v1/studio/environment';
  private generation = 0;
  readonly variables = signal<Record<string, unknown>>({});
  readonly rows = computed(() => {
    const variables = this.variables();
    return Object.keys(variables)
      .sort()
      .map((name) => {
        const value = variables[name];
        const type = value === null ? 'null' : Array.isArray(value) ? 'array' : typeof value;
        return {
          name,
          type,
          display: typeof value === 'string' ? value || '""' : JSON.stringify(value, null, 2),
        };
      });
  });
  @ViewChild('editor') private editor?: ElementRef<HTMLDialogElement>;
  readonly busy = signal(false);
  readonly loaded = signal(false);
  readonly message = signal('');
  selected = '';
  name = '';
  format: 'text' | 'json' = 'text';
  value = '';

  ngOnChanges(): void {
    this.generation++;
    this.variables.set({});
    this.editor?.nativeElement.close();
    this.message.set('');
    this.loaded.set(false);
    if (this.teamId) void this.load();
  }
  ngOnDestroy(): void {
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
        this.http.get<Record<string, unknown>>(this.endpoint, this.options),
      );
      if (generation === this.generation) {
        this.variables.set(data);
        this.loaded.set(true);
      }
    } catch (error) {
      if (generation === this.generation) this.message.set(this.errorMessage(error));
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }
  retry(): void {
    void this.load();
  }
  openEditor(name: string): void {
    if (!this.auth.canEdit() || (name && !this.auth.teamAdmin())) return;
    this.selected = name;
    this.name = name;
    const value = name ? this.variables()[name] : '';
    this.format = typeof value === 'string' ? 'text' : 'json';
    this.value = typeof value === 'string' ? value : JSON.stringify(value, null, 2);
    this.message.set('');
    this.editor?.nativeElement.showModal();
  }
  get duplicateName(): boolean {
    return !this.selected && Object.prototype.hasOwnProperty.call(this.variables(), this.name);
  }
  get jsonError(): string | null {
    if (this.format !== 'json') return null;
    try { JSON.parse(this.value); return null; }
    catch { return 'Enter valid JSON.'; }
  }
  async save(): Promise<void> {
    if (this.busy() || !this.loaded() || !this.auth.canEdit() || (this.selected && !this.auth.teamAdmin())) return;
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
  async remove(): Promise<void> {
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

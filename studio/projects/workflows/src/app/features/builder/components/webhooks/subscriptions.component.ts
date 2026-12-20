import {
  Component,
  Input,
  Output,
  EventEmitter,
  ViewChild,
  ElementRef,
  inject,
  signal,
  OnChanges,
  SimpleChanges,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import { injectDialogs, TableAction } from '@runloom/studio-platform';
import type {
  WorkflowDefinition,
  WebhookSubscription,
} from '../../../../core/models/workflow.types';
import { allDefinitionSteps } from '../../model/workflow-tree';
interface List {
  subscription_limit?: number;
  effective_delivery?: Record<
    string,
    {
      maximum_attempts: number;
      timeout_seconds: number;
      max_age_hours: number;
      retry_conflict?: boolean;
    }
  >;
  items: {
    id: string;
    name: string;
    status: string;
    authentication: { type: string };
    unsigned?: boolean;
  }[];
  events: string[];
  fields: string[];
}
const finals = ['run.completed', 'run.failed', 'run.cancelled', 'run.terminated', 'run.timed_out'];
@Component({
  selector: 'runloom-subscriptions',
  imports: [FormsModule, TableAction],
  templateUrl: './subscriptions.component.html',
  styleUrl: './subscriptions.component.scss',
})
export class WebhookSubscriptions implements OnChanges {
  @Input({ required: true }) public definition!: WorkflowDefinition;
  @Input() public editable = false;
  @Input() public saving = false;
  @Input() public beginEdit?: () => Promise<WorkflowDefinition | undefined>;
  public readonly acquiring = signal(false);
  @Output() public changed = new EventEmitter<void>();
  @ViewChild('dialog') public dialog?: ElementRef<HTMLDialogElement>;
  public readonly catalog = signal<List>({ items: [], events: [], fields: [] });
  public readonly error = signal('');
  public readonly url = '/api/v1/studio/webhook-destinations';
  private readonly dialogs = injectDialogs();
  private http = inject(HttpClient);
  public readonly groups = ['run', 'node', 'signal', 'callback', 'child'];
  public readonly presets = [
    'Final result',
    'Failures only',
    'Progress tracking',
    'External integration',
    'Workflow lifecycle',
    'Everything',
    'Custom',
  ];
  public readonly filters = [
    'node_ids',
    'node_types',
    'signal_names',
    'sources',
    'tags',
    'error_types',
  ];
  public draft?: WebhookSubscription;
  public body = '';
  public preset = 'Final result';
  public preview = '';
  public loading = signal(false);

  public ngOnChanges(c: SimpleChanges) {
    if (c['definition']?.previousValue && c['definition'].previousValue.id !== this.definition.id) {
      this.dialog?.nativeElement.close();
      this.draft = undefined;
    }
  }

  public async open() {
    this.draft = undefined;
    this.error.set('');
    this.dialog?.nativeElement.showModal();
    this.catalog.set({ items: [], events: [], fields: [] });
    this.loading.set(true);
    try {
      this.catalog.set(await firstValueFrom(this.http.get<List>(this.url)));
    } catch {
      this.error.set('Could not load webhook destinations.');
    } finally {
      this.loading.set(false);
    }
  }

  public target(id: string) {
    return this.catalog().items.find((x) => x.id === id);
  }

  public events(g: string) {
    return this.catalog().events.filter((e) => e.startsWith(g + '.'));
  }

  public async openEditor(h?: WebhookSubscription) {
    if (this.acquiring() || this.saving) return;
    if (!this.editable && this.beginEdit) {
      this.acquiring.set(true);
      const id = this.definition.id;
      try {
        const latest = await this.beginEdit();
        if (!this.dialog?.nativeElement.open || this.definition.id !== id) return;
        if (!latest || latest.id !== id) {
          this.error.set('Could not enter edit mode. Check the workflow lock and try again.');
          return;
        }
        if (h) {
          const subscriptionId = h.id;
          h = latest.webhooks?.find((s) => s.id === subscriptionId);
          if (!h) {
            this.error.set('This subscription no longer exists on the latest draft.');
            return;
          }
        } else if ((latest.webhooks?.length ?? 0) >= (this.catalog().subscription_limit ?? 20)) {
          this.error.set('The latest draft has reached its subscription limit.');
          return;
        }
      } finally {
        this.acquiring.set(false);
      }
    }
    if (h || this.editable || this.beginEdit) this.edit(h);
  }

  public edit(h?: WebhookSubscription) {
    this.preview = '';
    this.error.set('');
    this.preset = h ? 'Custom' : 'Final result';
    this.draft = h
      ? structuredClone(h)
      : {
          id: 'hook-' + crypto.randomUUID(),
          destination_id: this.catalog().items[0]?.id || '',
          events: [...finals],
          enabled: true,
          scope: 'self',
        };
    const d = this.draft;
    d.scope ??= 'self';
    d.include_draft_runs ??= false;
    d.payload ??= {};
    d.payload.mode ??= 'standard';
    d.payload.include ??= [];
    d.filters ??= {};
    // An empty policy inherits the destination, including on older subscriptions.
    const policy = d.delivery;
    if (
      !policy?.maximum_attempts &&
      !policy?.timeout_seconds &&
      !policy?.max_age_hours &&
      !policy?.retry_conflict
    ) {
      d.delivery = { inherit_defaults: true };
    }
    this.body = JSON.stringify(
      d.payload.body ?? { event: '${event.type}', execution: '${run.run_id}' },
      null,
      2,
    );
  }

  public choose(i: string) {
    const n = this.presets.indexOf(i),
      all = this.catalog().events;
    if (n < 6)
      this.draft!.events = [
        ...[
          finals,
          all.filter((k) => k.endsWith('.failed') || k === 'run.timed_out'),
          ['run.started', 'node.scheduled', 'node.completed', ...finals],
          [...this.events('callback'), ...finals],
          this.events('run'),
          all,
        ][n],
      ];
  }

  public toggle(a: string[], k: string) {
    const i = a.indexOf(k);
    if (i < 0) a.push(k);
    else a.splice(i, 1);
    this.preset = 'Custom';
  }

  public allSelected(d: WebhookSubscription, group: string) {
    const events = this.events(group);
    return events.length > 0 && events.every((event) => d.events.includes(event));
  }

  public group(d: WebhookSubscription, g: string) {
    const a = this.events(g);
    d.events = this.allSelected(d, g)
      ? d.events.filter((k) => !a.includes(k))
      : [...new Set([...d.events, ...a])];
    this.preset = 'Custom';
  }

  public get nodes() {
    return allDefinitionSteps(this.definition).map((n) => n.id);
  }

  public get hints() {
    return [
      'run.run_id',
      'run.is_test',
      'run.workflow_id',
      'run.root_workflow_id',
      'event.id',
      'event.type',
      'event.data.node.id',
      'event.data.output',
      ...Object.keys(this.definition.input_schema?.['properties'] || {}).map((k) => 'input.' + k),
      ...this.nodes.map((k) => 'steps.' + k + '.output'),
    ];
  }

  public suggest(el: HTMLTextAreaElement, hint: string) {
    el.setRangeText('"${' + hint + '}"', el.selectionStart, el.selectionEnd, 'end');
    this.body = el.value;
    el.focus();
  }

  public setFilter(d: WebhookSubscription, k: string, v: string) {
    d.filters![k] = v
      .split(',')
      .map((x) => x.trim())
      .filter(Boolean);
  }

  public render(d: WebhookSubscription) {
    this.error.set('');
    this.preview = '';
    try {
      this.preview = JSON.stringify(
        d.payload?.mode === 'custom'
          ? JSON.parse(this.body)
          : {
              event_id: 'evt_example',
              event_type: d.events[0],
              schema_version: '1.0',
              sequence: 1,
              workflow: { definition_id: this.definition.id, name: this.definition.name },
              execution: { workflow_id: 'example', run_id: 'sample' },
              data: {},
            },
        null,
        2,
      );
    } catch {
      this.error.set('Invalid JSON body.');
    }
  }
  public readonly testing = signal(false);

  public async test(id: string) {
    const target = this.target(id);
    if (!target || this.testing()) return;
    const accepted = await this.dialogs.confirm(
      `Runloom will send a real request with sample data to “${target.name}”. This may trigger actions at the destination.`,
      { title: 'Send test event?', confirmText: 'Send test event' },
    );
    if (!accepted || this.draft?.destination_id !== id || this.target(id) !== target) return;
    this.testing.set(true);
    try {
      const res = await firstValueFrom(
        this.http.post<{ status: number; error: string }>(this.url + '/' + id + '/test', {}),
      );
      if (this.draft?.destination_id === id)
        this.error.set(res.error || 'Test delivered · HTTP ' + res.status);
    } catch {
      if (this.draft?.destination_id === id) this.error.set('Test could not be sent.');
    } finally {
      this.testing.set(false);
    }
  }

  public save(d: WebhookSubscription) {
    if (!this.editable || this.saving) return;
    if (!d.events.length || !this.target(d.destination_id)) {
      this.error.set('Select a destination and at least one event.');
      return;
    }
    if (d.payload?.mode === 'custom') {
      try {
        const obj = JSON.parse(this.body);
        if (!obj || typeof obj !== 'object' || Array.isArray(obj)) throw Error();
        d.payload.body = obj;
      } catch {
        this.error.set('Enter a valid JSON object.');
        return;
      }
    } else if (d.payload) delete d.payload.body;
    const list = (this.definition.webhooks ??= []);
    const i = list.findIndex((x) => x.id === d.id);
    if (i < 0) list.push(d);
    else list[i] = d;
    this.changed.emit();
    this.draft = undefined;
    this.error.set('');
  }

  public async remove(i: number) {
    const subscription = this.definition.webhooks?.[i];
    if (!subscription || !this.editable || this.saving) return;
    const accepted = await this.dialogs.confirm(
      'This removes the subscription from the draft. Published versions keep their subscriptions.',
      { title: 'Remove subscription?', confirmText: 'Remove subscription', danger: true },
    );
    if (
      accepted &&
      this.editable &&
      !this.saving &&
      this.definition.webhooks?.[i] === subscription
    ) {
      this.definition.webhooks?.splice(i, 1);
      this.changed.emit();
    }
  }
}

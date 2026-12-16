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
import { TableAction } from '@runloom/studio-platform';
import type {
  WorkflowDefinition,
  WebhookSubscription,
} from '../../../../core/models/workflow.types';
import { allDefinitionSteps } from '../../model/workflow-tree';
interface List {
  subscription_limit?: number;
  effective_delivery?: Record<string, {
    maximum_attempts: number;
    timeout_seconds: number;
    max_age_hours: number;
    retry_conflict?: boolean;
  }>;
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
  @Input({ required: true }) definition!: WorkflowDefinition;
  @Input() editable = false;
  @Input() saving = false;
  @Input() beginEdit?: () => Promise<WorkflowDefinition | undefined>;
  readonly acquiring = signal(false);
  @Output() changed = new EventEmitter<void>();
  @ViewChild('dialog') dialog?: ElementRef<HTMLDialogElement>;
  readonly catalog = signal<List>({ items: [], events: [], fields: [] });
  readonly error = signal('');
  readonly url = '/api/v1/studio/webhook-destinations';
  private http = inject(HttpClient);
  readonly groups = ['run', 'node', 'signal', 'callback', 'child'];
  readonly presets = [
    'Final result',
    'Failures only',
    'Progress tracking',
    'External integration',
    'Workflow lifecycle',
    'Everything',
    'Custom',
  ];
  readonly filters = ['node_ids', 'node_types', 'signal_names', 'sources', 'tags', 'error_types'];
  draft?: WebhookSubscription;
  body = '';
  preset = 'Final result';
  preview = '';
  loading = signal(false);
  ngOnChanges(c: SimpleChanges) {
    if (c['definition']?.previousValue && c['definition'].previousValue.id !== this.definition.id) {
      this.dialog?.nativeElement.close();
      this.draft = undefined;
    }
  }
  async open() {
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
  target(id: string) {
    return this.catalog().items.find((x) => x.id === id);
  }
  events(g: string) {
    return this.catalog().events.filter((e) => e.startsWith(g + '.'));
  }
  async openEditor(h?: WebhookSubscription) {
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
  edit(h?: WebhookSubscription) {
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
    if (!policy?.maximum_attempts && !policy?.timeout_seconds && !policy?.max_age_hours && !policy?.retry_conflict) {
      d.delivery = { inherit_defaults: true };
    }
    this.body = JSON.stringify(
      d.payload.body ?? { event: '${event.type}', execution: '${run.run_id}' },
      null,
      2,
    );
  }
  choose(i: string) {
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
  toggle(a: string[], k: string) {
    const i = a.indexOf(k);
    if (i < 0) a.push(k);
    else a.splice(i, 1);
    this.preset = 'Custom';
  }
  allSelected(d: WebhookSubscription, group: string) {
    const events = this.events(group);
    return events.length > 0 && events.every((event) => d.events.includes(event));
  }
  group(d: WebhookSubscription, g: string) {
    const a = this.events(g);
    d.events = this.allSelected(d, g)
      ? d.events.filter((k) => !a.includes(k))
      : [...new Set([...d.events, ...a])];
    this.preset = 'Custom';
  }
  get nodes() {
    return allDefinitionSteps(this.definition).map((n) => n.id);
  }
  get hints() {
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
  suggest(el: HTMLTextAreaElement, hint: string) {
    el.setRangeText('"${' + hint + '}"', el.selectionStart, el.selectionEnd, 'end');
    this.body = el.value;
    el.focus();
  }
  setFilter(d: WebhookSubscription, k: string, v: string) {
    d.filters![k] = v
      .split(',')
      .map((x) => x.trim())
      .filter(Boolean);
  }
  render(d: WebhookSubscription) {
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
  async test(id: string) {
    if (!confirm('Send a real test request with synthetic data?')) return;
    try {
      const res = await firstValueFrom(
        this.http.post<{ status: number; error: string }>(this.url + '/' + id + '/test', {}),
      );
      this.error.set(res.error || 'Test delivered · HTTP ' + res.status);
    } catch {
      this.error.set('Test could not be sent.');
    }
  }
  save(d: WebhookSubscription) {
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
  remove(i: number) {
    if (this.editable && !this.saving && confirm('Remove this subscription from the draft?')) {
      this.definition.webhooks?.splice(i, 1);
      this.changed.emit();
    }
  }
}

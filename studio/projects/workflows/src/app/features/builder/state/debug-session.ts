import { diagnosticLocation, type Diagnostic } from './debug-checks';
import type { WorkflowDefinition } from '../../../core/models/workflow.types';
import type { DebugApi } from '../services/debug-api';
import { testFields, fieldError } from '../model/test-input';
import { parseObject } from './debug-node';
import type { DebugValue } from './debug-fixtures';

export interface Occurrence {
  id: string;
  node_id: string;
  status: string;
  type: string;
  path?: string;
  attempt?: number;
  origin?: string;
  error?: string;
  preview?: DebugValue;
  result?: DebugValue;
  override?: DebugValue;
  retryable?: boolean;
  stale?: boolean;
}

export interface DebugState {
  id: string;
  mode: 'dry_run' | 'mocked' | 'hybrid' | 'live';
  fingerprint: string;
  revision: number;
  status: string;
  pending_live?: { id: string; node: string; since: string };
  current?: string;
  current_node?: string;
  waiting_for?: 'approval' | 'wait' | 'callback' | 'signal' | 'pause';
  error?: string;
  history?: Occurrence[];
  ready?: Occurrence[];
  breakpoints?: string[];
}

export interface StartRequest {
  definition: WorkflowDefinition;
  input: DebugValue;
  mode: DebugState['mode'];
  breakpoints: string[];
  fingerprint: string;
}

export interface Command {
  action:
    | 'reconcile'
    | 'authorize'
    | 'provide'
    | 'step_into'
    | 'step_over'
    | 'continue'
    | 'retry'
    | 'stop'
    | 'mock'
    | 'override'
    | 'breakpoints';
  command_id: string;
  expected_revision: number;
  occurrence?: string;
  value?: unknown;
}

interface LiveReview {
  session: string;
  revision: number;
  occurrence: string;
  url: string;
  method: string;
  expires: number;
}

// The server rechecks the actual destination and access at dispatch. Never derive a
// grant from a mock, a free-form request preview, or a nested node with the same ID.
export function liveCandidate(
  definition: WorkflowDefinition,
  state: DebugState | undefined,
  occurrence: Occurrence | undefined,
  enabled: boolean,
): LiveReview | undefined {
  if (
    !enabled ||
    !state ||
    !occurrence ||
    state.pending_live ||
    !['hybrid', 'live'].includes(state.mode) ||
    !['paused', 'blocked'].includes(state.status) ||
    state.current !== occurrence.id ||
    occurrence.path !== state.id + '/' + occurrence.node_id ||
    occurrence.type !== 'http' ||
    occurrence.attempt !== 1 ||
    occurrence.stale
  )
    return;
  const location = diagnosticLocation(definition, occurrence.node_id);
  const node = location?.steps[location.index];
  const http = node?.http;
  if (
    !http ||
    (node?.retry && node.retry.maximum_attempts !== 1) ||
    Object.keys(http.headers ?? {}).length ||
    http.unredacted_keys?.length ||
    http.oauth_connection ||
    Object.keys(http.secret_headers ?? {}).length ||
    /[{}$]/.test(http.url) ||
    JSON.stringify(http).includes('${') ||
    !['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD'].includes(http.method)
  )
    return;
  try {
    const target = new URL(http.url);
    if (
      target.protocol !== 'https:' ||
      target.username ||
      target.password ||
      target.search ||
      target.hash
    )
      return;
  } catch {
    return;
  }
  return {
    session: state.id,
    revision: state.revision,
    occurrence: occurrence.id,
    url: http.url,
    method: http.method,
    expires: Date.now() + 30_000,
  };
}

export class DebugSession {
  public liveEnabled = false;

  public async capabilities(): Promise<void> {
    this.liveEnabled = false;
    const scope = this.scope();
    if (!scope) return;
    try {
      const result = await this.api.capabilities();
      this.liveEnabled = scope === this.scope() && result?.live_http === true;
    } catch {
      this.liveEnabled = false;
    }
    this.changed();
  }

  public async authorize(review: LiveReview, definition: WorkflowDefinition): Promise<void> {
    const current = liveCandidate(definition, this.state, this.selected, this.liveEnabled);
    if (
      !current ||
      review.expires <= Date.now() ||
      current.session !== review.session ||
      current.revision !== review.revision ||
      current.occurrence !== review.occurrence ||
      current.url !== review.url ||
      current.method !== review.method ||
      this.finding?.severity === 'error'
    ) {
      this.error = 'The request or permission changed. Review this action again.';
      return;
    }
    await this.send(
      'authorize',
      { method: review.method, url: review.url, confirm: true },
      review.occurrence,
    );
  }

  public get realMode(): boolean {
    return this.mode === 'hybrid' || this.mode === 'live';
  }

  public state?: DebugState;
  public diagnostics: Diagnostic[] = [];

  public get finding(): Diagnostic | undefined {
    return this.diagnostics.find(
      (issue) => issue.node_path === this.selected?.node_id && issue.severity !== 'info',
    );
  }
  public busy = false;
  public disconnected = false;
  public error = '';
  public sample = '{}';
  public mode: DebugState['mode'] = 'dry_run';
  public breakpoints: string[] = [];
  public selected?: Occurrence;
  public height = 450;
  public collapsed = false;
  public expanded = false;
  public visible = false;
  private snapshot = '';
  private generation = 0;
  private timer?: ReturnType<typeof setTimeout>;

  public constructor(
    private readonly api: DebugApi,
    private readonly scope: () => string,
    private readonly token: () => string,
    private readonly changed: () => void,
    private readonly remember: (id: string) => void = () => {},
  ) {}

  public get path(): Occurrence[] {
    const entries = new Map<string, Occurrence>();
    for (const step of [...(this.state?.history ?? []), ...(this.state?.ready ?? [])]) {
      entries.set(step.id, { ...step, ...entries.get(step.id) });
    }
    return [...entries.values()];
  }

  public get uncertain(): boolean {
    return (
      this.state?.status === 'uncertain' ||
      !!this.state?.history?.some((entry) => entry.status === 'uncertain')
    );
  }

  public get terminal(): boolean {
    return (
      !!this.state && ['stopped', 'completed', 'expired', 'uncertain'].includes(this.state.status)
    );
  }

  public get canStep(): boolean {
    return !this.busy && !this.disconnected && this.state?.status === 'paused';
  }

  public resize(height: number): void {
    this.height = Math.max(220, Math.min(height, 1200));
  }

  public toggle(id: string): void {
    if (this.busy) return;
    const next = this.breakpoints.includes(id)
      ? this.breakpoints.filter((node) => node !== id)
      : [...this.breakpoints, id];
    if (!this.state || this.terminal) this.breakpoints = next;
    else void this.send('breakpoints', next);
  }

  public async start(definition: WorkflowDefinition, resumeId = ''): Promise<void> {
    if (this.busy) return;
    if (this.uncertain || (this.realMode && !this.liveEnabled)) {
      this.error = 'Live actions unavailable. Verify access and reconcile any uncertain requests.';
      return;
    }
    const input = parseObject(this.sample);
    if (!input) {
      this.error = 'Enter a JSON object for the workflow input.';
      return;
    }
    const errors = testFields(definition.input_schema).flatMap((field) => {
      const error = fieldError(field, input);
      return error ? [field.label + ' · ' + error] : [];
    });
    if (errors.length) {
      this.error = errors.join(' ');
      return;
    }
    if (this.state && !this.terminal) {
      await this.send('stop');
      if (this.state?.status !== 'stopped') return;
    }
    this.snapshot = this.scope();
    const startGeneration = this.generation + 1;
    await this.request(async () => {
      const { fingerprint, diagnostics } = await this.api.checks(definition, input);
      if (startGeneration !== this.generation) return;
      if (!fingerprint || this.snapshot !== this.scope()) throw new Error();
      const state = resumeId
        ? await this.api.session(resumeId, this.token())
        : await this.api.start(
            { definition, input, mode: this.mode, breakpoints: this.breakpoints, fingerprint },
            this.token(),
          );
      if (resumeId && state.fingerprint !== fingerprint) {
        this.error =
          'The sample or draft differs from this session. Restore the original input to reconnect.';
        return;
      }
      if (startGeneration === this.generation) this.diagnostics = diagnostics ?? [];
      return state;
    });
  }

  public async reconnect(): Promise<void> {
    const id = this.state?.id;
    if (id) await this.request(() => this.api.session(id, this.token()));
  }

  public async provide(payload: string): Promise<void> {
    const state = this.state;
    if (!state?.waiting_for || state.status !== 'waiting' || this.busy) return;
    const value = state.waiting_for === 'wait' ? {} : parseObject(payload);
    if (!value || (state.waiting_for === 'approval' && typeof value['approved'] !== 'boolean')) {
      this.error = 'Provide a JSON object with the expected event fields.';
      return;
    }
    await this.send('provide', value, state.current);
  }

  public async send(
    action: Command['action'],
    value?: unknown,
    occurrence = this.state?.current,
  ): Promise<void> {
    const state = this.state;
    if (!state || this.disconnected || this.busy || (this.terminal && action !== 'reconcile'))
      return;
    if (action === 'retry' && (!this.selected?.retryable || this.selected.id !== occurrence))
      return;
    if (action === 'step_over' || action === 'step_into' || action === 'continue') {
      if (!this.canStep) return;
      if (
        action !== 'continue' &&
        this.selected &&
        state.ready?.some((step) => step.id === this.selected?.id)
      ) {
        occurrence = this.selected.id;
      }
    }
    if (action === 'provide' && state.status !== 'waiting') return;
    const body = {
      action,
      occurrence,
      value,
      expected_revision: state.revision,
      command_id: crypto.randomUUID(),
    };
    await this.request(async () => {
      await this.api.command(state.id, body, this.token());
      return this.api.session(state.id, this.token());
    });
  }

  private async request(call: () => Promise<DebugState | undefined>): Promise<void> {
    if (this.busy) return;
    if (!this.snapshot || this.snapshot !== this.scope()) {
      this.invalidate();
      return;
    }
    const generation = ++this.generation;
    clearTimeout(this.timer);
    this.busy = true;
    this.error = '';
    this.changed();
    try {
      const state = await call();
      if (generation !== this.generation || !state) return;
      if (this.scope() !== this.snapshot) {
        this.invalidate();
        return;
      }
      this.state = state;
      this.mode = state.mode ?? this.mode;
      this.breakpoints = state.breakpoints ?? [];
      this.selected = this.path.find((step) => step.id === state.current) ?? this.path.at(-1);
      this.disconnected = false;
      this.remember(this.terminal && !state.pending_live && !this.uncertain ? '' : state.id);
      if (state.status === 'running') this.timer = setTimeout(() => void this.reconnect(), 1000);
    } catch (error) {
      if (generation !== this.generation) return;
      const status = (error as { status?: number })?.status;
      if (this.scope() !== this.snapshot || [401, 403, 404, 410, 423].includes(status ?? 0)) {
        this.invalidate();
        this.error = 'Session unavailable. Check your editing access and restart.';
      } else {
        this.disconnected = !!this.state;
        this.error = this.disconnected
          ? 'Reconnect to check the outcome before continuing.'
          : 'Could not prepare this session. Check the sample and worker availability.';
      }
    } finally {
      if (generation === this.generation) this.busy = false;
      this.changed();
    }
  }

  public invalidate(): void {
    const active = !!this.state || this.busy;
    this.dispose();
    if (active) this.error = 'Draft or access changed. Start a new session.';
  }

  public dispose(): void {
    this.generation++;
    clearTimeout(this.timer);
    this.busy = false;
    this.disconnected = false;
    this.state = undefined;
    this.mode = 'dry_run';
    this.liveEnabled = false;
    this.selected = undefined;
    this.diagnostics = [];
  }
}

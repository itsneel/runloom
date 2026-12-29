import type { Diagnostic } from './debug-checks';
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
  mode: 'dry_run' | 'mocked';
  fingerprint: string;
  revision: number;
  status: string;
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

export class DebugSession {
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
    if (!state || this.disconnected || this.busy || this.terminal) return;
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
      this.remember(this.terminal ? '' : state.id);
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
    this.selected = undefined;
    this.diagnostics = [];
  }
}

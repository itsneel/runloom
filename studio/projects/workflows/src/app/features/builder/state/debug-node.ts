import type { WorkflowDefinition, WorkflowStep } from '../../../core/models/workflow.types';
import type { DebugValue } from './debug-fixtures';

export interface DebugSelection {
  definition: WorkflowDefinition;
  node: WorkflowStep;
  sample: string;
  origin: string;
  occurrence?: string;
  steps?: Record<string, DebugValue>;
  mock?: boolean;
}

export interface NodeRequest {
  definition: WorkflowDefinition;
  node_id: string;
  input: DebugValue;
  steps?: Record<string, DebugValue>;
  mode: 'dry_run' | 'mocked';
  mock?: DebugValue;
}

export interface NodeResponse {
  preview?: DebugValue;
  policy?: { status: string; message?: string; code?: string };
  result?: DebugValue;
  simulated: boolean;
  fingerprint: string;
  error?: string;
}

export function parseObject(text: string): DebugValue | undefined {
  try {
    const value = JSON.parse(text);
    return value && typeof value === 'object' && !Array.isArray(value) ? value : undefined;
  } catch {
    return;
  }
}

export class DebugNodeState {
  public sample: string;
  public response?: NodeResponse;
  public output?: DebugValue;
  public error = '';
  public elapsed = 0;
  public busy = false;
  public choice = 'Dry run';
  public custom = '{}';
  public upstream: string;
  private timer?: ReturnType<typeof setTimeout>;
  private request?: AbortController;

  public constructor(
    public readonly selection: DebugSelection,
    private readonly evaluate: (body: NodeRequest, signal: AbortSignal) => Promise<NodeResponse>,
    private readonly changed: () => void,
  ) {
    this.sample = selection.sample;
    this.upstream = JSON.stringify(selection.steps ?? {}, null, 2);
    if (selection.mock) this.choice = selection.node.type === 'http' ? 'Approved' : 'Custom';
  }

  public get dirty(): boolean {
    return (
      this.sample !== this.selection.sample ||
      this.custom !== '{}' ||
      this.upstream !== JSON.stringify(this.selection.steps ?? {}, null, 2)
    );
  }

  public reset(): void {
    this.upstream = JSON.stringify(this.selection.steps ?? {}, null, 2);
    this.edit(this.selection.sample);
  }

  public select(choice: string): void {
    this.choice = choice;
    this.edit(this.sample);
  }

  public edit(sample: string): void {
    this.sample = sample;
    this.invalidate();
    this.timer = setTimeout(() => void this.run(true), 350);
  }

  private invalidate(): void {
    this.dispose();
    this.response = undefined;
    this.output = undefined;
    this.error = '';
  }

  private mock(): DebugValue | undefined {
    switch (this.choice) {
      case 'Approved':
        return { status_code: 200, body: { status: 'approved', payment_id: 'mock-payment' } };
      case 'Declined':
        return { status_code: 402, body: { status: 'declined' } };
      case 'Timeout':
        return { error: 'timeout' };
      case 'Custom':
        return parseObject(this.custom);
      default:
        return;
    }
  }

  public async run(preview = false): Promise<void> {
    this.invalidate();
    const input = parseObject(this.sample),
      steps = parseObject(this.upstream);
    if (!input || !steps) {
      this.error = 'Enter a JSON object for the sample and upstream values.';
      this.changed();
      return;
    }
    const mock = preview ? undefined : this.mock();
    if (!preview && this.choice !== 'Dry run' && !mock) {
      this.error = 'Enter a mock response as a JSON object.';
      return;
    }
    const request = (this.request = new AbortController());
    this.busy = true;
    this.changed();
    const start = Date.now();
    try {
      const response = await this.evaluate(
        {
          definition: this.selection.definition,
          node_id: this.selection.node.id,
          input,
          steps: steps as Record<string, DebugValue>,
          mode: mock ? 'mocked' : 'dry_run',
          mock,
        },
        request.signal,
      );
      if (request.signal.aborted) return;
      this.response = response;
      this.error = response.error ?? '';
      if (!preview && !this.error) this.output = response.result;
    } catch {
      if (!request.signal.aborted) this.error = 'Unable to test this node. Check access and retry.';
    } finally {
      if (!request.signal.aborted) {
        this.elapsed = Date.now() - start;
        this.busy = false;
        this.changed();
      }
    }
  }

  public dispose(): void {
    clearTimeout(this.timer);
    this.request?.abort();
    this.busy = false;
  }
}

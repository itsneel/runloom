import type { WorkflowDefinition } from '../../../core/models/workflow.types';
import { rootPaths, allSteps, childPaths, type StepLocation } from '../model/workflow-tree';

export interface Diagnostic {
  code: string;
  category: string;
  severity: 'error' | 'warning' | 'info';
  node_path?: string;
  field?: string;
  message: string;
  action?: string;
}

export interface CheckReport {
  status: 'passed' | 'blocked' | 'unverified';
  diagnostics: Diagnostic[];
  fingerprint: string;
}

export function diagnosticLocation(
  definition: WorkflowDefinition,
  id?: string,
): StepLocation | undefined {
  if (!id) return;
  const matches = rootPaths(definition)
    .flatMap((root) => [root, ...allSteps(root).flatMap(childPaths)])
    .flatMap((steps) => steps.flatMap((step, index) => (step.id === id ? [{ steps, index }] : [])));
  return matches.length === 1 ? matches[0] : undefined;
}

export class DebugChecks {
  private generation = 0;
  public open = false;
  public error = '';
  public report?: CheckReport;

  public constructor(
    private readonly request: (definition: WorkflowDefinition) => Promise<CheckReport>,
    private readonly scope: () => string,
    private readonly changed: () => void,
  ) {}

  public async run(definition: WorkflowDefinition): Promise<void> {
    this.close();
    const generation = this.generation,
      scope = this.scope();
    if (!scope) return;
    this.open = true;
    this.changed();
    try {
      const report = await this.request(structuredClone(definition));
      if (generation === this.generation && scope === this.scope()) this.report = report;
    } catch {
      if (generation === this.generation)
        this.error = 'Unable to verify this draft. Check your access and try again.';
    } finally {
      if (generation === this.generation && scope !== this.scope()) this.close();
      this.changed();
    }
  }

  public close(): void {
    this.generation++;
    this.open = false;
    this.error = '';
    this.report = undefined;
  }
}

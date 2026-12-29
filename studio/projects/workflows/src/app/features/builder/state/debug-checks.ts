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

  private pending?: (ok: boolean) => void;
  public approvedFingerprint?: string;
  private checkedScope = '';

  public get publishing(): boolean {
    return !!this.pending;
  }

  public get canPublish(): boolean {
    const report = this.report;
    return !!(
      this.pending &&
      report?.fingerprint &&
      this.checkedScope === this.scope() &&
      (report.status === 'passed' ||
        (report.status === 'unverified' &&
          report.diagnostics.some((issue) => issue.severity === 'warning'))) &&
      !report.diagnostics.some((issue) => issue.severity === 'error')
    );
  }

  public get groups() {
    const labels: Record<string, string> = {
      definition: 'Workflow structure and expressions',
      resources: 'Team variables, secrets and connections',
      children: 'Child workflow versions',
      destinations: 'HTTP destinations',
      suites: 'Saved tests',
    };
    const findings = this.report?.diagnostics ?? [];
    const categories = new Set([
      ...Object.keys(labels),
      ...findings.map((issue) => issue.category),
    ]);
    return [...categories].map((category) => {
      const issues = findings.filter((issue) => issue.category === category);
      const blocked = issues.some((issue) => issue.severity === 'error');
      const status = blocked
        ? 'Blocked'
        : issues.length
          ? 'See details'
          : category === 'suites'
            ? 'Unavailable'
            : 'No findings';
      return { category, label: labels[category] ?? category, issues, blocked, status };
    });
  }

  public confirm(definition: WorkflowDefinition): Promise<boolean> {
    this.close();
    return new Promise((resolve) => {
      this.approvedFingerprint = undefined;
      this.pending = resolve;
      void this.refresh(definition);
    });
  }

  public approve(): void {
    if (!this.canPublish) return;
    this.approvedFingerprint = this.report?.fingerprint;
    this.pending?.(true);
    this.pending = undefined;
    this.close();
  }

  public async run(definition: WorkflowDefinition): Promise<void> {
    this.close();
    await this.refresh(definition);
  }

  public async refresh(definition: WorkflowDefinition): Promise<void> {
    this.generation++;
    this.report = undefined;
    this.error = '';
    const generation = this.generation,
      scope = this.scope();
    if (!scope) {
      this.close();
      return;
    }
    this.checkedScope = scope;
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
    this.pending?.(false);
    this.pending = undefined;
    this.generation++;
    this.open = false;
    this.error = '';
    this.report = undefined;
  }
}

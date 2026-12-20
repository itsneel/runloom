import type {
  CanvasLayout,
  DefinitionSummary,
  StepType,
  WorkflowDefinition,
  WorkflowStep,
} from '../../../core/models/workflow.types';
import {
  allSteps,
  rootPaths,
  availableID,
  containsPath,
  decisionPath,
  duplicateTree,
  parallelPath,
} from '../model/workflow-tree';
import { FIXED_SECRET_NAME } from '../model/http-options';
import type { StepLocation } from '../model/workflow-tree';
import { makeStep, slug } from '../model/workflow-defaults';
import { workflowPalette, PaletteItem } from '../model/node-presentation';
import type { BuilderFeedback } from './builder-context';

interface WorkflowEditorContext extends BuilderFeedback {
  readonly definition: WorkflowDefinition;
  readonly canEditWorkflow: boolean;
  readonly saving: boolean;
  readonly documentGeneration: number;
  readonly definitions: DefinitionSummary[];
  readonly defaultStorageID?: string;
  readonly publishedChildren: DefinitionSummary[];
  readonly webhookUrl: string;
  markChanged(): void;
  restoreInspectorDefinition(definition: WorkflowDefinition): void;
  confirm(
    message: string,
    options: { title: string; confirmText: string; danger: boolean },
  ): Promise<boolean>;
}

// HTTP header names match in any letter case, so reuse an existing "authorization" key.
function authorizationHeaderKey(
  headers: Record<string, unknown>,
  fallback = 'Authorization',
): string {
  return Object.keys(headers).find((name) => name.toLowerCase() === 'authorization') ?? fallback;
}

// Owns canvas selection and unfinished node fields, never a second workflow copy.
export class WorkflowEditor {
  public constructor(private readonly context: WorkflowEditorContext) {}

  public nodeInsertIndex = 0;
  public nodeInsertSteps?: WorkflowStep[];
  public selectedContainer?: WorkflowStep[];

  public get selectedSteps(): WorkflowStep[] {
    return this.selectedContainer ?? this.context.definition.steps;
  }

  public get rootSteps(): WorkflowStep[] {
    return rootPaths(this.context.definition).flat();
  }

  public get nodeCount(): number {
    return allSteps(this.rootSteps).length + (this.context.definition.signal_handlers?.length || 0);
  }
  public readonly emptyPositions = {};

  public updateCanvasLayout(positions: Record<string, { x: number; y: number }>): void {
    this.updateAnnotations({ ...this.context.definition.layout, positions });
  }

  public updateAnnotations(layout: CanvasLayout): void {
    if (!this.context.canEditWorkflow || this.context.saving) return;
    if (Object.keys(layout.positions).length || layout.notes?.length || layout.sections?.length)
      this.context.definition.layout = layout;
    else delete this.context.definition.layout;
    this.context.markChanged();
  }
  public readonly stepDataDrafts = new Map<WorkflowStep, string>();
  public readonly schemaDrafts = new Map<WorkflowStep | WorkflowDefinition, string>();

  public schemaText(target: WorkflowStep | WorkflowDefinition): string {
    return (
      this.schemaDrafts.get(target) ??
      this.objectText('steps' in target ? target.input_schema : target.output_schema)
    );
  }

  public setSchema(target: WorkflowStep | WorkflowDefinition, raw: string): void {
    if (!this.context.canEditWorkflow || this.context.saving) return;
    try {
      const value: unknown = JSON.parse(raw);
      if (!value || typeof value !== 'object' || Array.isArray(value))
        throw new Error('Schema must be an object');
      if ('steps' in target) target.input_schema = value as Record<string, unknown>;
      else if (Object.keys(value).length) target.output_schema = value as Record<string, unknown>;
      else delete target.output_schema;
      this.schemaDrafts.delete(target);
      this.context.markChanged();
    } catch {
      this.schemaDrafts.set(target, raw);
      this.context.notify(
        'Schema must be a valid JSON object. Fix it before saving or testing.',
        true,
      );
    }
  }
  public readonly emailRecipientDrafts = new WeakMap<
    WorkflowStep,
    Partial<Record<'to' | 'cc' | 'bcc', string>>
  >();
  // The Authorization header seen during one edit of the Authorization secret field: whether it
  // existed, its prefix (possibly none) and its allowed_secrets.
  private readonly apiSecretEdits = new WeakMap<
    WorkflowStep,
    { existed: boolean; key?: string; prefix?: string; allowed_secrets?: string[] }
  >();
  public selectedIndex = -1;
  public inspectorOpen = false;
  private inspectorBaseline?: { generation: number; snapshot: string };
  public nodePickerOpen = false;
  public nodeSearch = '';

  public get selectedStep(): WorkflowStep | undefined {
    return this.selectedSteps[this.selectedIndex];
  }

  private inspectorSnapshot(): string {
    const steps = allSteps(this.rootSteps);
    return JSON.stringify({
      definition: { ...this.context.definition, version: 0 },
      data: steps.map((step) => this.stepDataDrafts.get(step) ?? null),
      schemas: steps.map((step) => this.schemaDrafts.get(step) ?? null),
      inputSchema: this.schemaDrafts.get(this.context.definition) ?? null,
      recipients: steps.map((step) => this.emailRecipientDrafts.get(step) ?? null),
    });
  }

  private beginInspector(): void {
    if (!this.inspectorOpen || !this.inspectorBaseline) {
      this.inspectorBaseline = {
        generation: this.context.documentGeneration,
        snapshot: this.inspectorSnapshot(),
      };
    }
    this.inspectorOpen = true;
  }

  public get inspectorChanged(): boolean {
    return (
      !!this.inspectorBaseline &&
      this.inspectorBaseline.generation === this.context.documentGeneration &&
      this.inspectorBaseline.snapshot !== this.inspectorSnapshot()
    );
  }

  public closeInspector(): void {
    this.inspectorOpen = false;
    this.inspectorBaseline = undefined;
  }

  public discardInspector(): boolean {
    const baseline = this.inspectorBaseline;
    if (
      !baseline ||
      baseline.generation !== this.context.documentGeneration ||
      !this.context.canEditWorkflow ||
      this.context.saving
    )
      return false;
    const saved = JSON.parse(baseline.snapshot) as {
      definition: WorkflowDefinition;
      data: (string | null)[];
      schemas: (string | null)[];
      inputSchema: string | null;
      recipients: (Partial<Record<'to' | 'cc' | 'bcc', string>> | null)[];
    };
    this.context.restoreInspectorDefinition(saved.definition);
    this.selectedContainer = undefined;
    this.selectedIndex = -1;
    this.nodeInsertSteps = undefined;
    this.stepDataDrafts.clear();
    this.schemaDrafts.clear();
    const steps = allSteps(this.rootSteps);
    steps.forEach((step, index) => {
      if (saved.data[index] !== null) this.stepDataDrafts.set(step, saved.data[index]);
      if (saved.schemas[index] !== null) this.schemaDrafts.set(step, saved.schemas[index]);
      if (saved.recipients[index]) this.emailRecipientDrafts.set(step, saved.recipients[index]!);
    });
    if (saved.inputSchema !== null)
      this.schemaDrafts.set(this.context.definition, saved.inputSchema);
    this.closeInspector();
    this.context.markChanged();
    return true;
  }

  public get filteredPalette(): PaletteItem[] {
    const query = this.nodeSearch.trim().toLowerCase();
    if (!query) return workflowPalette;
    return workflowPalette.filter((item) =>
      `${item.label} ${item.summary} ${item.type}`.toLowerCase().includes(query),
    );
  }

  public addStep(type: StepType, operation?: PaletteItem['operation']): void {
    if (!this.context.canEditWorkflow) return;
    const steps = this.nodeInsertSteps ?? this.context.definition.steps;
    if (
      steps !== this.context.definition.steps &&
      !rootPaths(this.context.definition).some(
        (root) => root === steps || root.some((step) => containsPath(step, steps)),
      )
    ) {
      this.nodePickerOpen = false;
      this.context.notify('The workflow changed. Choose the target path again.', true);
      return;
    }
    if (
      type === 'end' &&
      (parallelPath(this.rootSteps, steps) || this.nodeInsertIndex !== steps.length)
    ) {
      this.context.notify(
        'Place End last in a path, outside parallel branches and AI Decision action paths.',
        true,
      );
      return;
    }
    if (type === 'fail' && this.nodeInsertIndex !== steps.length) {
      this.context.notify('Place Fail last in its path.', true);
      return;
    }
    if (type === 'decision' && decisionPath(this.rootSteps, steps)) {
      this.context.notify(
        'AI Decision nodes cannot be nested inside another AI Decision action path.',
        true,
      );
      return;
    }
    if (['end', 'fail'].includes(steps[this.nodeInsertIndex - 1]?.type)) {
      this.context.notify('No nodes can follow End or Fail.', true);
      return;
    }
    const step = duplicateTree(
      makeStep(type, this.context.definition, this.context.publishedChildren),
      this.rootSteps,
      false,
    );
    if (
      type === 'end' &&
      (this.context.definition.signal_handlers ?? []).some(
        (handler) =>
          handler.steps === steps || handler.steps.some((node) => containsPath(node, steps)),
      )
    ) {
      step.name = 'Return from handler';
      step.message = 'Return from signal handler';
    }
    if (step.file && this.context.defaultStorageID)
      step.file.connection_id = this.context.defaultStorageID;
    if (operation === 'slack-send') {
      step.name = 'Send Slack message';
      step.integration = { operation, connection_id: '', parameters: { channel: '', text: '' } };
    }
    const before =
      steps[this.nodeInsertIndex - 1]?.id ??
      (steps === this.context.definition.steps ? '@trigger' : '');
    const after = steps[this.nodeInsertIndex]?.id;
    const section = this.context.definition.layout?.sections?.find(
      (s) => !s.collapsed && s.members.includes(before) && after && s.members.includes(after),
    );
    section?.members.push(step.id);
    steps.splice(this.nodeInsertIndex, 0, step);
    this.selectedContainer = steps;
    this.selectedIndex = this.nodeInsertIndex;
    this.beginInspector();
    this.nodePickerOpen = false;
    this.nodeSearch = '';
    this.context.markChanged();
  }

  public openNodePicker(
    insertIndex = this.context.definition.steps.length,
    steps = this.context.definition.steps,
  ): void {
    if (!this.context.canEditWorkflow) return;
    this.nodeInsertIndex = insertIndex;
    this.nodeInsertSteps = steps;
    this.nodePickerOpen = true;
    this.inspectorOpen = false;
  }

  public selectHandler(): void {
    this.selectedContainer = undefined;
    this.selectedIndex = -1;
    this.inspectorOpen = false;
    this.nodePickerOpen = false;
  }

  public selectTrigger(): void {
    this.selectedContainer = undefined;
    this.selectedIndex = -1;
    this.beginInspector();
    this.nodePickerOpen = false;
  }

  public setTriggerType(type: 'manual' | 'webhook'): void {
    if (this.context.definition.kind === 'child') return;
    this.context.definition.trigger =
      type === 'manual'
        ? { type: 'manual' }
        : {
            type: 'webhook',
            path: `${this.context.definition.id}-hook`.slice(0, 64),
            method: 'POST',
          };
    this.context.markChanged();
  }

  public async copyWebhookUrl(): Promise<void> {
    if (!this.context.webhookUrl) return;
    await navigator.clipboard.writeText(this.context.webhookUrl);
    this.context.notify('Webhook URL copied.');
  }

  public selectStep(index: number, steps = this.context.definition.steps): void {
    this.selectedContainer = steps;
    this.selectedIndex = index;
    this.beginInspector();
    this.nodePickerOpen = false;
  }

  public duplicateStep(index: number, steps = this.context.definition.steps): void {
    if (!this.context.canEditWorkflow) return;
    if (['end', 'fail'].includes(steps[index].type)) {
      this.context.notify('A path can only end once.', true);
      return;
    }
    const copy = duplicateTree(steps[index], this.rootSteps);
    steps.splice(index + 1, 0, copy);
    this.selectedContainer = steps;
    this.selectedIndex = index + 1;
    this.context.markChanged();
  }

  public removeStep(index: number, steps = this.context.definition.steps): void {
    if (!this.context.canEditWorkflow) return;
    for (const child of allSteps([steps[index]])) {
      this.stepDataDrafts.delete(child);
      this.schemaDrafts.delete(child);
    }
    steps.splice(index, 1);
    this.selectedContainer = steps;
    this.selectedIndex = Math.min(index, steps.length - 1);
    if (!steps.length) this.inspectorOpen = false;
    this.context.markChanged();
  }

  public moveStep(index: number, offset: number): void {
    const steps = this.selectedSteps;
    if (index + offset < 0 || index + offset >= steps.length) return;
    this.moveGraphNode({
      from: { steps, index },
      to: { steps, index: index + offset + (offset > 0 ? 1 : 0) },
    });
  }

  public moveGraphNode({ from, to }: { from: StepLocation; to: StepLocation }): void {
    if (!this.context.canEditWorkflow) return;
    const step = from.steps[from.index];
    if (!step || containsPath(step, to.steps)) {
      this.context.notify('A node cannot be placed inside its own branch.', true);
      return;
    }
    const destination = to.index - (from.steps === to.steps && from.index < to.index ? 1 : 0);
    const target = to.steps.filter((_, index) => from.steps !== to.steps || index !== from.index);
    if (
      allSteps([step]).some((node) => node.type === 'decision') &&
      decisionPath(this.rootSteps, to.steps)
    ) {
      this.context.notify(
        'AI Decision nodes cannot be nested inside another AI Decision action path.',
        true,
      );
      return;
    }
    if (
      ['end', 'fail'].includes(target[destination - 1]?.type) ||
      (allSteps([step]).some((node) => node.type === 'end') &&
        parallelPath(this.rootSteps, to.steps)) ||
      (['end', 'fail'].includes(step.type) && destination !== target.length)
    ) {
      this.context.notify(
        'Place End last in a path, outside parallel branches and AI Decision action paths.',
        true,
      );
      return;
    }
    from.steps.splice(from.index, 1);
    to.steps.splice(destination, 0, step);
    this.selectStep(destination, to.steps);
    this.context.markChanged();
  }

  public addParallelBranch(step: WorkflowStep): void {
    if (
      !this.context.canEditWorkflow ||
      !['parallel', 'decision'].includes(step.type) ||
      (step.branches?.length ?? 0) >= (step.type === 'decision' ? 20 : 50)
    )
      return;
    step.branches ??= [];
    const id = availableID('path', new Set(step.branches.map((branch) => branch.id)));
    step.branches.push(
      step.type === 'decision' ? { id, description: '', steps: [] } : { id, steps: [] },
    );
    this.context.markChanged();
  }

  public setContinueOnError(step: WorkflowStep, enabled: boolean): void {
    if (!this.context.canEditWorkflow) return;
    if (enabled) step.continue_on_error = true;
    else delete step.continue_on_error;
    this.context.markChanged();
  }

  public renameBranch(step: WorkflowStep, index: number, value: string): void {
    if (!this.context.canEditWorkflow || !step.branches) return;
    step.branches[index].id = availableID(
      slug(value),
      new Set(step.branches.filter((_, i) => i !== index).map((branch) => branch.id)),
    );
    this.context.markChanged();
  }

  public async removeBranch(step: WorkflowStep, index: number): Promise<void> {
    if (
      !this.context.canEditWorkflow ||
      !step.branches ||
      step.branches.length <= (step.type === 'decision' ? 1 : 2)
    )
      return;
    const branch = step.branches[index],
      generation = this.context.documentGeneration;
    if (
      branch.steps.length &&
      !(await this.context.confirm('Remove this path and all its nodes?', {
        title: 'Remove path?',
        confirmText: 'Remove path',
        danger: true,
      }))
    )
      return;
    if (
      !this.context.canEditWorkflow ||
      generation !== this.context.documentGeneration ||
      step.branches[index] !== branch
    )
      return;
    for (const child of allSteps(branch.steps)) {
      this.stepDataDrafts.delete(child);
      this.schemaDrafts.delete(child);
    }
    step.branches.splice(index, 1);
    this.context.markChanged();
  }

  public conditionText(value: unknown): string {
    return typeof value === 'string' ? value : (JSON.stringify(value) ?? '');
  }

  public setDecisionMode(step: WorkflowStep, mode: 'single' | 'multiple' | 'agent'): void {
    if (!this.context.canEditWorkflow) return;
    step.decision = {
      mode,
      execution: 'sequential',
      max_rounds: mode === 'agent' ? 5 : 1,
      max_actions: mode === 'single' ? 1 : 10,
    };
    this.context.markChanged();
  }

  public setConditionValue(step: WorkflowStep, field: 'left' | 'right', raw: string): void {
    if (!this.context.canEditWorkflow) return;
    step.if ??= { left: '', operator: 'equals', right: '' };
    try {
      step.if[field] = JSON.parse(raw);
    } catch {
      step.if[field] = raw;
    }
    this.context.markChanged();
  }

  public setConditionOperator(step: WorkflowStep, operator: string): void {
    if (!this.context.canEditWorkflow) return;
    step.if ??= { left: '', operator: 'equals', right: '' };
    step.if.operator = operator;
    this.context.markChanged();
  }

  public updateMetadata(): void {
    this.context.definition.id = slug(this.context.definition.id);
    this.context.markChanged();
  }

  public updateStep(value?: string): void {
    if (!this.selectedStep) return;
    const previous = this.selectedStep.id;
    const id = this.uniqueId(slug(value ?? previous), this.selectedStep);
    this.selectedStep.id = id;
    const layout = this.context.definition.layout;
    if (layout && previous !== id) {
      for (const prefix of ['', '@join:']) {
        if (Object.hasOwn(layout.positions, prefix + previous)) {
          layout.positions[prefix + id] = layout.positions[prefix + previous];
          delete layout.positions[prefix + previous];
        }
      }
      for (const note of layout.notes ?? []) if (note.pin === previous) note.pin = id;
      for (const section of layout.sections ?? [])
        section.members = section.members.map((member) => (member === previous ? id : member));
    }
    this.context.markChanged();
  }

  public setOptionalNumber(field: 'timeout_seconds', raw: string): void {
    if (!this.selectedStep) return;
    this.selectedStep[field] = raw === '' ? undefined : Number(raw);
    this.context.markChanged();
  }

  public setObjectField(field: 'with', raw: string): void {
    if (!this.selectedStep) return;
    try {
      const value = JSON.parse(raw);
      if (!value || typeof value !== 'object' || Array.isArray(value)) {
        throw new Error('Input data must be a JSON object.');
      }
      this.selectedStep[field] = value as Record<string, unknown>;
      this.stepDataDrafts.delete(this.selectedStep);
      this.context.markChanged();
      this.context.notify('Step data updated.');
    } catch (error) {
      this.stepDataDrafts.set(this.selectedStep, raw);
      this.context.notify(`That data is not valid JSON: ${this.context.errorText(error)}`, true);
    }
  }

  public setHTTPData(raw: string): void {
    const step = this.selectedStep;
    if (!step) return;
    try {
      const value = JSON.parse(raw);
      if (
        !value ||
        typeof value !== 'object' ||
        Array.isArray(value) ||
        typeof value.url !== 'string' ||
        typeof value.method !== 'string'
      )
        throw new Error('API configuration needs a URL and method.');
      step.http = value;
      this.stepDataDrafts.delete(step);
      this.apiSecretEdits.delete(step);
      this.context.markChanged();
    } catch {
      this.stepDataDrafts.set(step, raw);
      this.context.notify('API configuration must be valid JSON with a URL and method.', true);
    }
  }

  public httpDataText(step: WorkflowStep): string {
    return this.stepDataDrafts.get(step) ?? this.objectText(step.http);
  }

  public databaseDraft(step: WorkflowStep): string | null {
    return this.stepDataDrafts.get(step) ?? null;
  }

  public setDatabaseDraft(step: WorkflowStep, raw: string | null): void {
    if (raw !== null) this.stepDataDrafts.set(step, raw);
    else this.stepDataDrafts.delete(step);
    this.context.markForCheck();
  }

  public setAPISecret(name: string): void {
    const step = this.selectedStep;
    const h = step?.http;
    if (!this.context.canEditWorkflow || !step || !h) return;
    if (this.stepDataDrafts.has(step)) {
      // Keep the unfinished request JSON (and the save block) until the user fixes it.
      this.context.notify(
        'Fix the request configuration JSON before changing the Authorization secret.',
        true,
      );
      return;
    }
    // A new request reference also updates the dynamic secret controls.
    const secretHeaders = { ...h.secret_headers };
    // A blank or partial value in the middle of an edit must not lose the list for the next expression.
    const kept = this.apiSecretEdits.get(step) ?? { existed: false };
    // A blank value deletes the header, so the edit also keeps the key's letter case.
    const key = authorizationHeaderKey(secretHeaders, kept.key);
    const existing = secretHeaders[key];
    if (existing) {
      kept.existed = true;
      kept.key = key;
      kept.prefix = existing.prefix;
      if (existing.allowed_secrets?.length) kept.allowed_secrets = existing.allowed_secrets;
    }
    this.apiSecretEdits.set(step, kept);
    if (name) {
      const next: { secret: string; prefix?: string; allowed_secrets?: string[] } = {
        secret: name,
      };
      // An existing header keeps its prefix, including none. Only a new header defaults to Bearer.
      const prefix = kept.existed ? kept.prefix : 'Bearer ';
      if (prefix !== undefined) next.prefix = prefix;
      // Only a complete fixed secret name drops the list. A partial or mistyped expression keeps it.
      if (!FIXED_SECRET_NAME.test(name) && kept.allowed_secrets?.length) {
        next.allowed_secrets = kept.allowed_secrets;
      }
      secretHeaders[key] = next;
    } else delete secretHeaders[key];
    step.http = { ...h, secret_headers: secretHeaders };
    this.context.markChanged();
  }

  public apiSecretName(step: WorkflowStep): string {
    const headers = step.http?.secret_headers;
    return (headers && headers[authorizationHeaderKey(headers)]?.secret) || '';
  }

  // The hint under the Authorization secret field. It shows the value sent: the header's prefix,
  // the prefix kept while the field is cleared during an edit, or Bearer for a new header.
  // The template shows it as text, so <secret> is not markup.
  public apiSecretHint(step: WorkflowStep): string {
    const headers = step.http?.secret_headers;
    const header = headers && headers[authorizationHeaderKey(headers)];
    const kept = this.apiSecretEdits.get(step);
    const prefix = (header ? header.prefix : kept?.existed ? kept.prefix : 'Bearer ') ?? '';
    return `Sent as Authorization: ${prefix}<secret>. Create the team secret under Management, then enter its name here.`;
  }

  // Leaving the Authorization secret field commits the edit. Switching to another window (to copy a name) does not.
  public endAPISecretEdit(step: WorkflowStep): void {
    if (typeof document !== 'undefined' && !document.hasFocus()) return;
    this.apiSecretEdits.delete(step);
  }

  public setEmailRecipients(field: 'to' | 'cc' | 'bcc', value: string): void {
    if (!this.context.canEditWorkflow || !this.selectedStep?.email) return;
    const drafts = this.emailRecipientDrafts.get(this.selectedStep) || {};
    drafts[field] = value;
    this.emailRecipientDrafts.set(this.selectedStep, drafts);
    this.selectedStep.email[field] = value
      .split(/[,\n]/)
      .map((address) => address.trim())
      .filter(Boolean);
    this.context.markChanged();
  }

  public emailRecipientsText(step: WorkflowStep, field: 'to' | 'cc' | 'bcc'): string {
    return this.emailRecipientDrafts.get(step)?.[field] ?? (step.email?.[field] || []).join('\n');
  }

  public stepDataText(step: WorkflowStep): string {
    return this.stepDataDrafts.get(step) ?? this.objectText(step.with);
  }

  public objectText(value: unknown): string {
    return JSON.stringify(value ?? {}, null, 2);
  }

  public setRetryAttempts(step: WorkflowStep, attempts: number): void {
    if (!this.context.canEditWorkflow) return;
    step.retry = { ...step.retry, maximum_attempts: attempts };
    this.context.markChanged();
  }

  public nodeConfigurationReady(step: WorkflowStep): boolean {
    switch (step.type) {
      case 'http':
        return !!step.http;
      case 'file':
        return !!step.file;
      case 'database':
        return !!step.database;
      case 'integration':
        return (
          !!step.integration &&
          typeof step.integration.parameters === 'object' &&
          step.integration.parameters !== null &&
          !Array.isArray(step.integration.parameters)
        );
      case 'transform':
        return (
          !!step.data &&
          Array.isArray(step.data.fields) &&
          step.data.fields.every((field) => field !== null && typeof field === 'object')
        );
      case 'collection':
      case 'merge':
        return !!step.data && typeof step.data === 'object';
      case 'guard':
        return (
          step.branches?.length === 2 &&
          step.branches.every((branch) => Array.isArray(branch?.steps))
        );
      case 'repeat':
        return (
          !!step.repeat?.until &&
          step.branches?.length === 1 &&
          Array.isArray(step.branches[0]?.steps)
        );
      case 'foreach':
        return (
          !!step.foreach &&
          Array.isArray(step.branches) &&
          step.branches.length === 1 &&
          Array.isArray(step.branches[0]?.steps)
        );
      case 'llm':
        return (
          !step.llm_task ||
          (typeof step.llm_task === 'object' &&
            (step.llm_task.labels === undefined ||
              (Array.isArray(step.llm_task.labels) &&
                step.llm_task.labels.every((label) => typeof label === 'string'))) &&
            (step.llm_task.fields === undefined ||
              (Array.isArray(step.llm_task.fields) &&
                step.llm_task.fields.every(
                  (field) => field !== null && typeof field === 'object',
                ))))
        );
      case 'email':
        return !!step.email;
      case 'code':
        return !!step.code;
      case 'condition':
        return !!step.if;
      case 'decision':
        return !!step.decision;
      default:
        return true;
    }
  }

  public setWorkflowKind(kind: 'main' | 'child'): void {
    this.context.definition.kind = kind;
    if (kind === 'child') this.context.definition.trigger = { type: 'manual' };
    this.context.markChanged();
  }

  public selectSubworkflow(id: string): void {
    if (!this.selectedStep) return;
    this.selectedStep.definition_id = id;
    this.selectedStep.version =
      this.context.definitions.find((item) => item.id === id)?.latest_version || 0;
    this.context.markChanged();
  }

  public uniqueId(candidate: string, ignore?: WorkflowStep): string {
    return availableID(
      candidate,
      new Set([
        ...allSteps(this.rootSteps)
          .filter((step) => step !== ignore)
          .map((step) => step.id),
        ...(this.context.definition.signal_handlers ?? []).map((handler) => handler.id),
      ]),
    );
  }
}

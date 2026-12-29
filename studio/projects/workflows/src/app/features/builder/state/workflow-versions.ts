import type { WorkflowApiService } from '../../../core/api/workflow-api.service';
import type {
  RetirementConsent,
  ParentReference,
  DefinitionCommit,
  DefinitionHistory,
  WorkflowDefinition,
} from '../../../core/models/workflow.types';
import type { BuilderFeedback } from './builder-context';

interface WorkflowVersionsContext extends BuilderFeedback {
  readonly retired: boolean;
  promptRetirement(name: string): Promise<RetirementConsent | null>;
  showParents(parents: ParentReference[]): void;
  acknowledgeRetirement(id: string): Promise<void>;
  readonly definition: WorkflowDefinition;
  readonly projectBusy: boolean;
  readonly canEditWorkflow: boolean;
  readonly ownsEdit: boolean;
  readonly documentGeneration: number;
  readonly workflowProjectId: string;
  readonly destroyed: boolean;
  readonly hasUnsavedChanges: boolean;
  readonly hasSavedDraft: boolean;
  draftValidationError: string;
  canSaveEditors(allowOpenInspector?: boolean): boolean;
  editSnapshot(): string;
  ensureNewDraftLock(): Promise<boolean>;
  acceptSaved(definition: WorkflowDefinition, snapshot: string, projectId?: string): void;
  loadDefinitions(): Promise<void>;
  checkDraftValidation(definition: WorkflowDefinition): Promise<string>;
  confirmDiscardChanges(): Promise<boolean>;
  confirm(
    message: string,
    options: { title: string; confirmText: string; danger: boolean },
  ): Promise<boolean>;
  confirmChecks(): Promise<boolean>;
  readonly checkFingerprint?: string;
  refreshChecks(): void;
  promptPublish(initial: string): Promise<string | null>;
  advanceGeneration(): number;
  canApplyResponse(generation: number, snapshot: string): boolean;
  replaceDefinition(definition: WorkflowDefinition): void;
  selectFirstStep(): void;
  syncJson(): void;
  saveSettled?(): void;
  nodeRenames?(): { renames: Record<string, string>; saved(): void };
}

// Commit/publish/history orchestration; draft ownership stays with the builder.
export class WorkflowVersions {
  public constructor(
    private readonly api: WorkflowApiService,
    private readonly context: WorkflowVersionsContext,
  ) {}

  public versionOpen = false;
  public saving = false;
  public lastWriteSucceeded = false;
  public saveFailed = false;
  public definitionHistory?: DefinitionHistory;
  public commitMessage = 'Updated workflow';
  private publishPending = false;

  public async save(
    automatic = false,
    allowOpenInspector = false,
    message = this.commitMessage,
  ): Promise<boolean> {
    if (
      this.saving ||
      this.context.projectBusy ||
      !this.context.canEditWorkflow ||
      !this.context.canSaveEditors(allowOpenInspector)
    )
      return false;
    this.saving = true;
    this.lastWriteSucceeded = false;
    this.saveFailed = false;
    const generation = this.context.documentGeneration;
    const renames = this.context.nodeRenames?.();
    const submitted = structuredClone(this.context.definition);
    const projectId = this.context.workflowProjectId;
    const snapshot = this.context.editSnapshot();
    try {
      if (!(await this.context.ensureNewDraftLock())) return false;
      const saved = await this.api.save(
        submitted,
        automatic ? 'Autosave draft' : message.trim() || 'Updated workflow',
        projectId,
        renames?.renames,
      );
      if (this.context.destroyed || generation !== this.context.documentGeneration) return false;
      renames?.saved();
      this.context.acceptSaved(saved, snapshot, projectId);
      this.lastWriteSucceeded = true;
      await this.context.loadDefinitions();
      if (this.versionOpen) await this.loadDefinitionHistory();
      const validationError = await this.context.checkDraftValidation(saved);
      if (this.context.destroyed || generation !== this.context.documentGeneration) return false;
      if (!this.context.hasUnsavedChanges) this.context.draftValidationError = validationError;
      if (!automatic)
        this.context.notify(
          this.context.hasUnsavedChanges
            ? 'Draft committed. Newer edits are still unsaved.'
            : validationError
              ? 'Draft saved. Fix the validation errors before publishing or testing.'
              : 'Draft committed to workflow history.',
        );
      return (
        generation === this.context.documentGeneration &&
        !this.context.destroyed &&
        !this.context.hasUnsavedChanges
      );
    } catch (error) {
      this.saveFailed = true;
      this.context.handleError(error);
      return false;
    } finally {
      this.saving = false;
      this.context.saveSettled?.();
      this.context.markForCheck();
    }
  }

  public async publish(): Promise<void> {
    if (
      this.publishPending ||
      this.saving ||
      this.context.projectBusy ||
      !this.context.canEditWorkflow
    )
      return;
    const generation = this.context.documentGeneration;
    const snapshot = this.context.editSnapshot();
    const note = this.commitMessage.trim();
    const initial =
      note && note !== 'Updated workflow' ? note : `Publish ${this.context.definition.name}`;
    this.publishPending = true;
    try {
      const message = await this.context.promptPublish(initial);
      if (
        !message ||
        this.context.destroyed ||
        generation !== this.context.documentGeneration ||
        snapshot !== this.context.editSnapshot() ||
        !this.context.canEditWorkflow
      )
        return;
      await this.publishConfirmed(message);
    } finally {
      this.publishPending = false;
    }
  }

  private async publishConfirmed(message: string): Promise<void> {
    if (this.context.hasUnsavedChanges || !this.context.hasSavedDraft || !this.context.ownsEdit) {
      if (!(await this.save(false, false, 'Save draft before publishing'))) return;
    } else if (
      this.saving ||
      this.context.projectBusy ||
      !this.context.canEditWorkflow ||
      !this.context.canSaveEditors()
    ) {
      return;
    }
    if (this.context.draftValidationError) {
      this.context.notify(
        'Draft saved, but publishing is blocked: ' + this.context.draftValidationError,
        true,
      );
      return;
    }
    const generation = this.context.documentGeneration;
    const snapshot = this.context.editSnapshot();
    if (
      !(await this.context.confirmChecks()) ||
      this.context.destroyed ||
      !this.context.canEditWorkflow ||
      generation !== this.context.documentGeneration ||
      snapshot !== this.context.editSnapshot() ||
      this.context.hasUnsavedChanges ||
      this.saving
    )
      return;
    this.saving = true;
    try {
      const published = await this.api.publish(
        this.context.definition.id,
        message,
        this.context.checkFingerprint,
      );
      if (this.context.destroyed || generation !== this.context.documentGeneration) return;
      this.context.acceptSaved(published, snapshot);
      await this.context.loadDefinitions();
      if (this.versionOpen) await this.loadDefinitionHistory();
      this.commitMessage = 'Updated workflow';
      this.context.notify(
        `Version ${published.version} is published.${this.context.hasUnsavedChanges ? ' Newer edits are still unsaved.' : ''}`,
      );
    } catch (error) {
      this.context.handleError(error);
      if (
        !this.context.destroyed &&
        generation === this.context.documentGeneration &&
        [409, 422].includes((error as { status?: number }).status ?? 0)
      ) {
        this.context.refreshChecks();
      }
    } finally {
      this.saving = false;
      this.context.markForCheck();
    }
  }

  public async retire(id: string, version: number, retryPause = false): Promise<void> {
    const ctx = this.context;
    const generation = ctx.documentGeneration;

    const ready = () =>
      !ctx.destroyed &&
      !this.saving &&
      !ctx.projectBusy &&
      generation === ctx.documentGeneration &&
      ctx.definition.id === id;
    if (!ready()) return;
    let consent: RetirementConsent | null = null;
    if (retryPause) {
      if (
        !this.definitionHistory?.retired ||
        this.definitionHistory.definition_id !== id ||
        !this.definitionHistory.schedule_pause_pending
      )
        return;
    } else {
      if (!ctx.canEditWorkflow || ctx.retired) return;
      if (ctx.hasUnsavedChanges) {
        ctx.notify('Save or discard your changes before permanently retiring this workflow.', true);
        return;
      }
      const snapshot = ctx.editSnapshot();
      consent = await ctx.promptRetirement(ctx.definition.name);
      if (
        !consent ||
        !ready() ||
        ctx.retired ||
        !ctx.canEditWorkflow ||
        ctx.hasUnsavedChanges ||
        snapshot !== ctx.editSnapshot()
      )
        return;
    }
    this.saving = true;
    try {
      await this.api.retire(id, version, consent ?? undefined);
      if (ctx.destroyed || generation !== ctx.documentGeneration) return;
      await ctx.acknowledgeRetirement(id);
      await Promise.all([ctx.loadDefinitions(), this.loadDefinitionHistory()]);
      ctx.notify(
        retryPause
          ? 'Schedule pauses complete.'
          : 'Workflow permanently retired. Existing runs can finish.',
      );
    } catch (error) {
      if (ctx.destroyed || generation !== ctx.documentGeneration) return;
      const parents = (error as { error?: { parents?: ParentReference[] } })?.error?.parents;
      if (Array.isArray(parents) && parents.length) {
        ctx.showParents(parents);
        return;
      }
      // Schedule reconciliation can fail after retirement has committed.
      await Promise.all([ctx.loadDefinitions(), this.loadDefinitionHistory()]);
      if (ctx.retired) {
        await ctx.acknowledgeRetirement(id);
        ctx.notify('Permanently retired. Check History for any pending schedule pauses.', true);
      } else ctx.handleError(error);
    } finally {
      this.saving = false;
      ctx.markForCheck();
    }
  }

  public async openVersions(): Promise<void> {
    this.versionOpen = true;
    await this.loadDefinitionHistory();
  }

  public async restoreCommit(commit: DefinitionCommit): Promise<void> {
    if (!this.context.ownsEdit || !this.context.canEditWorkflow) return;
    if (
      !(await this.context.confirm(
        `${this.context.hasUnsavedChanges ? 'Discard your unsaved workflow changes? ' : ''}Restore commit #${commit.sequence} as a new draft? Published versions will not change.`,
        { title: 'Restore workflow draft?', confirmText: 'Restore draft', danger: true },
      ))
    ) {
      return;
    }
    if (!this.context.ownsEdit || !this.context.canEditWorkflow) return;
    const generation = this.context.advanceGeneration();
    const snapshot = this.context.editSnapshot();
    try {
      const definition = await this.api.restoreCommit(
        this.context.definition.id,
        commit.commit_id,
        `Restore commit #${commit.sequence}: ${commit.message}`,
      );
      if (!this.context.canApplyResponse(generation, snapshot)) return;
      this.context.replaceDefinition(definition);
      this.context.selectFirstStep();
      this.context.syncJson();
      await Promise.all([this.context.loadDefinitions(), this.loadDefinitionHistory()]);
      this.context.notify(`Commit #${commit.sequence} restored as a new draft.`);
    } catch (error) {
      this.context.handleError(error);
    } finally {
      this.context.markForCheck();
    }
  }

  public async openPublishedVersion(version: number): Promise<void> {
    if (!(await this.context.confirmDiscardChanges())) return;
    const generation = this.context.advanceGeneration();
    const snapshot = this.context.editSnapshot();
    try {
      const definition = await this.api.getDefinition(this.context.definition.id, version);
      if (!this.context.canApplyResponse(generation, snapshot)) return;
      this.context.replaceDefinition(definition);
      this.context.selectFirstStep();
      this.context.syncJson();
      this.versionOpen = false;
      this.context.notify(
        this.context.retired
          ? `Retired version ${version} opened read-only.`
          : `Published version ${version} opened. Editing it creates a new draft.`,
      );
    } catch (error) {
      this.context.handleError(error);
    } finally {
      this.context.markForCheck();
    }
  }

  public commitKindLabel(commit: DefinitionCommit): string {
    if (commit.kind === 'publish') return `Published v${commit.published_version}`;
    if (commit.kind === 'restore') return 'Restored snapshot';
    return 'Draft commit';
  }

  public async loadDefinitionHistory(): Promise<void> {
    try {
      const id = this.context.definition.id;
      const history = await this.api.definitionHistory(id);
      if (!this.context.destroyed && this.context.definition.id === id) {
        this.definitionHistory = history;
        if (history.retired) await this.context.acknowledgeRetirement(id);
      }
    } catch (error) {
      this.definitionHistory = undefined;
      this.context.handleError(error);
    } finally {
      this.context.markForCheck();
    }
  }
}

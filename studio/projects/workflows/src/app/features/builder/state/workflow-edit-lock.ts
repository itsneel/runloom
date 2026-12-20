import type { EditLockStatus, WorkflowApiService } from '../../../core/api/workflow-api.service';
import type { WorkflowDefinition } from '../../../core/models/workflow.types';
import type { BuilderFeedback } from './builder-context';

const reloadKey = 'runloom.workflow.edit-reload';

interface EditLockContext extends BuilderFeedback {
  readonly definition: WorkflowDefinition;
  readonly isNewWorkflow: boolean;
  readonly saving: boolean;
  readonly projectBusy: boolean;
  readonly documentGeneration: number;
  readonly destroyed: boolean;
  readonly builderOpen: boolean;
  canEdit(): boolean;
  editorScope(): string;
  confirmDiscardChanges(): Promise<boolean>;
  replaceDefinition(definition: WorkflowDefinition, saved: boolean): void;
  openDefinition(id: string, discardConfirmed: boolean): Promise<void>;
}

export class WorkflowEditLock {
  public constructor(
    private readonly api: WorkflowApiService,
    private readonly context: EditLockContext,
  ) {}

  public start(): void {
    this.lockTimer = setInterval(() => void this.refreshEditLock(), 20000);
  }

  public dispose(): void {
    clearInterval(this.lockTimer);
    void this.releaseEditing();
  }

  public editLock?: EditLockStatus;
  public acquiringEdit = false;
  public editingId = '';
  public editingToken = '';
  public editUntil = 0;
  public editLost = false;
  public lockTimer?: ReturnType<typeof setInterval>;
  public renewingEdit = false;

  public get ownsEdit(): boolean {
    return (
      this.editingId === this.context.definition.id &&
      !!this.editingToken &&
      Date.now() < this.editUntil
    );
  }

  public get canEditWorkflow(): boolean {
    return (
      this.context.canEdit() &&
      !this.acquiringEdit &&
      !this.editLost &&
      (this.ownsEdit || (this.context.isNewWorkflow && !this.editingToken))
    );
  }

  public get editMessage(): string {
    if (this.editLost || (this.editingToken && !this.ownsEdit))
      return 'Editing connection lost. Your unsaved changes are kept. Copy them from JSON before reloading to edit.';
    if (this.ownsEdit) return 'You are editing. Other sessions have read-only access.';
    if (this.editLock?.locked)
      return `${this.editLock.owner_name || 'Another team member'} is editing this workflow. Read-only until they finish.`;
    return this.context.canEdit()
      ? 'Select a node to edit its settings, or choose Edit workflow to change the canvas.'
      : 'You can inspect this workflow with viewer access.';
  }

  public get editingInterrupted(): boolean {
    return this.editLost || (!!this.editingToken && !this.ownsEdit);
  }

  public async releaseEditing(): Promise<void> {
    const id = this.editingId,
      token = this.editingToken;
    this.editingId = '';
    this.editingToken = '';
    this.editUntil = 0;
    this.context.markForCheck();
    if (!id || !token) return;
    this.api.setEditToken(id);
    try {
      await this.api.editLock(id, 'DELETE', token);
    } catch {
      /* Lease expires if the network is unavailable. */
    }
  }

  // Only hand off the token when the document is leaving. A new tab can copy
  // sessionStorage from its opener, so never keep the live token there.
  public prepareReload(): void {
    if (
      !this.ownsEdit ||
      this.editLost ||
      this.context.destroyed ||
      this.context.isNewWorkflow ||
      !this.context.canEdit()
    )
      return;
    try {
      const scope = this.context.editorScope();
      if (!scope) return;
      sessionStorage.setItem(
        reloadKey,
        JSON.stringify({
          scope,
          path: location.pathname,
          id: this.editingId,
          token: this.editingToken,
          until: this.editUntil,
        }),
      );
    } catch {
      /* Storage can be disabled. The server lease will expire normally. */
    }
  }

  public takeReload(): { id: string; token: string } | undefined {
    try {
      const raw = sessionStorage.getItem(reloadKey);
      if (!raw) return;
      sessionStorage.removeItem(reloadKey);
      const navigation = performance.getEntriesByType('navigation')[0] as
        PerformanceNavigationTiming | undefined;
      if (!this.context.canEdit()) return;
      if (navigation?.type !== 'reload') {
        // Keycloak login-required redirects a reload back to this path as a
        // navigation. Its callback query has already been removed from location.
        if (navigation?.type !== 'navigate' || !navigation.name) return;
        const callback = new URL(navigation.name);
        if (
          callback.pathname !== location.pathname ||
          !callback.searchParams.has('code') ||
          !callback.searchParams.has('state')
        )
          return;
      }
      const saved = JSON.parse(raw);
      if (
        saved.scope &&
        saved.scope === this.context.editorScope() &&
        saved.path === location.pathname &&
        typeof saved.id === 'string' &&
        typeof saved.token === 'string' &&
        /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i.test(saved.token) &&
        Date.now() < saved.until
      ) {
        return { id: saved.id, token: saved.token };
      }
    } catch {
      /* Missing or invalid tab state opens the normal preview. */
    }
    return undefined;
  }

  public async editWorkflow(resumeToken?: string): Promise<WorkflowDefinition | undefined> {
    const id = this.context.definition.id,
      generation = this.context.documentGeneration;
    if (
      !this.context.canEdit() ||
      this.acquiringEdit ||
      this.context.saving ||
      this.context.projectBusy ||
      !(await this.context.confirmDiscardChanges())
    )
      return;
    if (
      this.acquiringEdit ||
      this.context.destroyed ||
      generation !== this.context.documentGeneration
    )
      return;
    this.acquiringEdit = true;
    const token = resumeToken ?? crypto.randomUUID();
    let acquired = false;
    await this.releaseEditing();
    try {
      const started = Date.now();
      // Reload can renew this exact lease, never acquire a replacement.
      let lock = await this.api.editLock(id, resumeToken ? 'PUT' : 'POST', token);
      // An autosave from the previous page may still be committing.
      for (let attempt = 0; resumeToken && lock.writing && attempt < 5; attempt++) {
        await new Promise((resolve) => setTimeout(resolve, 250));
        if (this.context.destroyed || generation !== this.context.documentGeneration) return;
        lock = await this.api.editLock(id, 'PUT', token);
      }
      acquired = true;
      if (lock.writing) throw new Error('A previous write is still in progress.');
      const latest = await this.api.getDefinition(id, 0);
      if (this.context.destroyed || generation !== this.context.documentGeneration) {
        await this.api.editLock(id, 'DELETE', token);
        return;
      }
      this.context.replaceDefinition(latest, true);
      this.editingId = id;
      this.editingToken = token;
      this.editLock = lock;
      this.editUntil = started + Math.min(lock.ttl_seconds * 1000, 60000);
      this.editLost = false;
      this.api.setEditToken(id, token);
      this.context.notify('Latest draft loaded. You have exclusive editing access.');
      return latest;
    } catch (error) {
      if (resumeToken && !acquired) return undefined;
      await this.api.editLock(id, 'DELETE', token).catch(() => undefined);
      if (!this.context.destroyed && generation === this.context.documentGeneration)
        this.context.handleError(error);
      return undefined;
    } finally {
      this.acquiringEdit = false;
      this.context.markForCheck();
    }
  }

  public async finishEditing(): Promise<void> {
    if (
      this.context.saving ||
      this.context.projectBusy ||
      !(await this.context.confirmDiscardChanges())
    )
      return;
    await this.releaseEditing();
    this.editLost = false;
    // Reload after an explicit discard so a stale draft cannot be edited later.
    await this.context.openDefinition(this.context.definition.id, true);
  }

  public async ensureNewDraftLock(): Promise<boolean> {
    if (this.ownsEdit) return true;
    if (!this.canEditWorkflow || !this.context.isNewWorkflow) return false;
    const id = this.context.definition.id,
      generation = this.context.documentGeneration,
      token = crypto.randomUUID();
    const started = Date.now();
    this.acquiringEdit = true;
    try {
      const lock = await this.api.editLock(id, 'POST', token);
      // A name collision must not overwrite a workflow created since list load.
      let exists = false;
      try {
        await this.api.getDefinition(id, 0);
        exists = true;
      } catch (error) {
        if ((error as { status?: number }).status !== 404) throw error;
      }
      if (exists)
        throw new Error(
          'A workflow with this ID already exists. Open its latest draft before editing.',
        );
      if (
        this.context.destroyed ||
        generation !== this.context.documentGeneration ||
        id !== this.context.definition.id
      ) {
        await this.api.editLock(id, 'DELETE', token);
        return false;
      }
      this.editingId = id;
      this.editingToken = token;
      this.editLock = lock;
      this.editUntil = started + Math.min(lock.ttl_seconds * 1000, 60000);
      this.api.setEditToken(id, token);
      return this.ownsEdit;
    } catch (error) {
      await this.api.editLock(id, 'DELETE', token).catch(() => undefined);
      this.context.handleError(error);
      return false;
    } finally {
      this.acquiringEdit = false;
      this.context.markForCheck();
    }
  }

  public async refreshEditLock(): Promise<void> {
    if (
      this.context.destroyed ||
      !this.context.builderOpen ||
      this.acquiringEdit ||
      this.renewingEdit
    )
      return;
    const id = this.context.definition.id,
      token = this.editingToken,
      generation = this.context.documentGeneration;
    this.renewingEdit = true;
    const started = Date.now();
    try {
      const lock = await this.api.editLock(id, token && !this.editLost ? 'PUT' : 'GET', token);
      if (
        this.context.destroyed ||
        generation !== this.context.documentGeneration ||
        token !== this.editingToken
      )
        return;
      this.editLock = lock;
      if (token && !this.editLost)
        this.editUntil = started + Math.min(lock.ttl_seconds * 1000, 60000);
    } catch (error) {
      if (generation === this.context.documentGeneration && token === this.editingToken && token) {
        this.editUntil = 0;
        this.editLost = true;
        this.context.notify(
          'Editing lock could not be renewed. Your changes are kept, but saving is blocked. Copy JSON before reloading.',
          true,
        );
      }
    } finally {
      this.renewingEdit = false;
      this.context.markForCheck();
    }
  }
}

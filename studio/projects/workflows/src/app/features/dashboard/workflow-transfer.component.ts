import { downloadTemplate, loadCatalog, type LibraryItem } from './workflow-library';
import { CommonModule } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import {
  ChangeDetectorRef,
  Component,
  ElementRef,
  EventEmitter,
  Input,
  Output,
  ViewChild,
  inject,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { AuthService } from '@runloom/studio-platform';
import { firstValueFrom } from 'rxjs';
import type {
  DefinitionSummary,
  WorkflowDefinition,
  WorkflowProject,
} from '../../core/models/workflow.types';

interface Release {
  format: string;
  source_team: string;
  root: WorkflowDefinition;
  children: Record<string, WorkflowDefinition>;
  requirements: string[];
}
interface Preview {
  current: WorkflowDefinition | null;
  proposed: WorkflowDefinition;
  expected: string;
  problems: string[];
  warnings: string[];
  unchanged: boolean;
}
type Mode = 'duplicate' | 'export' | 'import';
type DestinationAction = 'create' | 'upgrade';

@Component({
  selector: 'runloom-workflow-transfer',
  imports: [CommonModule, FormsModule],
  templateUrl: './workflow-transfer.component.html',
  styleUrl: './workflow-transfer.component.scss',
})
export class WorkflowTransfer {
  @Input() public projectId = 'default';
  @Input() public projects: WorkflowProject[] = [];
  @Output() public saved = new EventEmitter<void>();
  @ViewChild('dialog') public dialog!: ElementRef<HTMLDialogElement>;
  @ViewChild('file') public file?: ElementRef<HTMLInputElement>;

  public readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly cd = inject(ChangeDetectorRef);
  private sourceTeam = this.auth.teamId();
  private readonly base = '/api/v1/studio';
  public mode: Mode = 'duplicate';
  public item?: DefinitionSummary;
  public version = 0;
  public team = '';
  public project = '';
  public targets: WorkflowProject[] = [];
  public id = '';
  public name = '';
  public bundle?: Release;
  public entries: WorkflowDefinition[] = [];
  public entry = 0;
  public destinationAction: DestinationAction = 'create';
  public existingWorkflows: DefinitionSummary[] = [];
  public preview?: Preview;
  public differences: Array<{ path: string; before: string; after: string }> = [];
  public truncatedDiff = false;
  public overrides = '';
  public mapping = false;
  public busy = false;
  public issue = '';
  public notice = '';

  public get teams() {
    return this.auth
      .organizations()
      .flatMap((org) =>
        org.teams
          .filter((t) => t.id === this.sourceTeam || (this.auth.teamAdmin() && t.role === 'admin'))
          .map((team) => ({ id: team.id, label: org.name + ' / ' + team.name })),
      );
  }

  public get versions() {
    return (
      this.item?.published_versions ?? (this.item?.latest_version ? [this.item.latest_version] : [])
    );
  }

  public open(mode: Mode, item?: DefinitionSummary) {
    this.sourceTeam = this.auth.teamId();
    this.mode = mode;
    this.selectedTemplate = undefined;
    this.library = undefined;
    this.item = item;
    this.team = this.sourceTeam;
    this.project = this.projectId;
    this.targets = this.projects;
    this.version = mode === 'duplicate' && item?.has_draft ? 0 : (item?.latest_version ?? 0);
    this.id = '';
    this.name = (item?.name ?? '') + ' (copy)';
    this.bundle = undefined;
    this.entries = [];
    this.entry = 0;
    this.destinationAction = 'create';
    this.existingWorkflows = [];
    this.resetMappings();
    this.notice = '';
    if (this.file) this.file.nativeElement.value = '';
    this.cd.markForCheck();
    this.dialog.nativeElement.showModal();
  }

  public invalidate() {
    this.preview = undefined;
    this.issue = '';
  }

  public resetMappings() {
    this.invalidate();
    this.overrides = '';
    this.mapping = false;
  }

  private async action(task: () => Promise<void>) {
    if (this.busy) return;
    this.busy = true;
    this.issue = '';
    try {
      await task();
    } catch (e) {
      const detail = (e as { error?: { detail?: string } }).error?.detail;
      this.issue = detail || (e instanceof Error ? e.message : 'Transfer failed. Try again.');
    } finally {
      this.busy = false;
      this.cd.markForCheck();
    }
  }

  public async changeTeam(id: string) {
    this.team = id;
    this.project = '';
    this.targets = [];
    this.resetDestination();
    await this.action(async () => {
      this.targets = await firstValueFrom(
        this.http.get<WorkflowProject[]>(this.base + '/projects', {
          headers: { 'X-Runloom-Team': id },
        }),
      );
      this.project = this.targets.find((p) => p.id === 'default')?.id ?? this.targets[0]?.id ?? '';
      await this.loadDestinations();
    });
  }
  public library?: LibraryItem[];
  public selectedTemplate?: LibraryItem;

  public async browseLibrary() {
    await this.action(async () => {
      this.library = await loadCatalog();
      this.selectedTemplate = undefined;
    });
  }

  public selectTemplate(item?: LibraryItem) {
    this.selectedTemplate = item;
    this.bundle = undefined;
    this.entries = [];
    if (this.file) this.file.nativeElement.value = '';
    this.resetMappings();
  }

  public async useTemplate(item: LibraryItem) {
    await this.action(async () => {
      this.selectTemplate(item);
      const file = await downloadTemplate(item);
      await this.parseRelease(file);
    });
  }

  public async readFile(file?: File) {
    this.selectedTemplate = undefined;
    await this.action(() => this.parseRelease(file));
  }

  private async parseRelease(file?: File) {
    this.bundle = undefined;
    this.entries = [];
    this.resetMappings();
    if (!file) return;
    if (file.size > 3 * 1024 * 1024) throw new Error('Release file exceeds 3 MiB.');
    const release: Release = JSON.parse(await file.text());
    if (
      release?.format !== 'runloom.workflow-release/v1' ||
      !release.source_team ||
      !release.root?.id ||
      !release.children ||
      typeof release.children !== 'object' ||
      !Array.isArray(release.requirements)
    )
      throw new Error('Select a Runloom workflow release file.');
    this.bundle = release;
    this.entries = [release.root, ...Object.values(release.children)];
    this.chooseEntry(0);
  }

  public chooseEntry(index: number) {
    this.resetMappings();
    this.entry = index;
    const d = this.entries[index];
    this.destinationAction = 'create';
    this.id = '';
    this.name = d.name;
    this.version = d.version;
  }

  private resetDestination() {
    this.id = '';
    this.name =
      this.mode === 'duplicate'
        ? (this.item?.name ?? '') + ' (copy)'
        : this.entries[this.entry].name;
    this.existingWorkflows = [];
    this.resetMappings();
  }

  private async loadDestinations() {
    if (this.destinationAction !== 'upgrade' || !this.project) return;
    const workflows = await firstValueFrom(
      this.http.get<DefinitionSummary[]>(this.base + '/definitions', {
        params: { project_id: this.project },
        headers: { 'X-Runloom-Team': this.team },
      }),
    );
    this.existingWorkflows = workflows.filter(
      (workflow) =>
        !workflow.retired &&
        (this.mode !== 'duplicate' ||
          this.team !== this.sourceTeam ||
          workflow.id !== this.item?.id),
    );
  }

  public async chooseDestinationAction(action: DestinationAction) {
    this.destinationAction = action;
    this.resetDestination();
    await this.action(() => this.loadDestinations());
  }

  public selectWorkflow(id: string) {
    this.id = id;
    this.name = this.existingWorkflows.find((workflow) => workflow.id === id)?.name ?? '';
    this.resetMappings();
  }

  public async changeProject(project: string) {
    this.project = project;
    await this.chooseDestinationAction(this.destinationAction);
  }

  public async download() {
    await this.action(async () => {
      const release = await firstValueFrom(
        this.http.get<Release>(
          this.base + '/definitions/' + encodeURIComponent(this.item!.id) + '/release',
          { params: { version: this.version }, headers: { 'X-Runloom-Team': this.sourceTeam } },
        ),
      );
      const url = URL.createObjectURL(
        new Blob([JSON.stringify(release)], { type: 'application/json' }),
      );
      const link = document.createElement('a');
      link.href = url;
      link.download = release.root.id + '-v' + release.root.version + '.runloom.json';
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      this.dialog.nativeElement.close();
      this.notice = 'Release exported.';
    });
  }

  private payload() {
    return {
      mode: this.mode,
      destination_action: this.destinationAction,
      source_id: this.item?.id ?? this.entries[this.entry]?.id,
      version: this.version,
      team: this.team,
      project: this.project,
      id: this.id || undefined,
      name: this.name,
      release: this.bundle,
      candidate: this.mapping ? JSON.parse(this.overrides) : undefined,
    };
  }

  private compare(current: WorkflowDefinition | null, proposed: WorkflowDefinition) {
    this.differences = [];
    this.truncatedDiff = false;
    if (!current) return;

    const format = (value: unknown) => (value === undefined ? '(absent)' : JSON.stringify(value));

    const isRecord = (value: unknown): value is Record<string, unknown> =>
      typeof value === 'object' && value !== null;

    const visit = (path: string, left: unknown, right: unknown) => {
      if (Object.is(left, right) || this.truncatedDiff) return;
      if (isRecord(left) && isRecord(right) && Array.isArray(left) === Array.isArray(right)) {
        const keys = new Set([...Object.keys(left), ...Object.keys(right)]);
        for (const key of keys) visit(path + '/' + key, left[key], right[key]);
      } else if (this.differences.length < 100) {
        this.differences.push({ path, before: format(left), after: format(right) });
      } else {
        this.truncatedDiff = true;
      }
    };
    visit('', current, proposed);
  }

  public async review() {
    this.invalidate();
    await this.action(async () => {
      this.preview = await firstValueFrom(
        this.http.post<Preview>(this.base + '/transfers/preview', this.payload(), {
          headers: { 'X-Runloom-Team': this.sourceTeam },
        }),
      );
      this.id = this.preview.proposed.id;
      this.compare(this.preview.current, this.preview.proposed);
    });
  }

  public editMappings() {
    if (!this.preview) return;
    this.mapping = true;
    this.overrides = JSON.stringify(this.preview.proposed, null, 2);
    this.invalidate();
  }

  public async apply() {
    const preview = this.preview;
    if (!preview || preview.problems?.length) return;
    await this.action(async () => {
      this.preview = undefined;
      const result = await firstValueFrom(
        this.http.post<{ unchanged: boolean }>(
          this.base + '/transfers/apply',
          { ...this.payload(), expected: preview.expected },
          { headers: { 'X-Runloom-Team': this.sourceTeam } },
        ),
      );
      this.notice = result.unchanged
        ? 'The destination draft already matches.'
        : 'Draft saved in ' +
          (this.teams.find((t) => t.id === this.team)?.label ?? this.team) +
          ' / ' +
          (this.targets.find((p) => p.id === this.project)?.name ?? this.project) +
          '.';
      this.dialog.nativeElement.close();
      this.saved.emit();
    });
  }
}

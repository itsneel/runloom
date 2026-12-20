import { WorkflowExamplePicker } from './workflow-examples.component';
import type { WorkflowExample } from './workflow-library';
import { WorkflowHistoryDialog } from './workflow-history-dialog.component';
import { WorkflowTransfer } from './workflow-transfer.component';
import { CommonModule } from '@angular/common';
import { Component, EventEmitter, Input, Output, ViewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TableAction, UiIcon } from '@runloom/studio-platform';
import { DefinitionSummary, WorkflowProject } from '../../core/models/workflow.types';
import { filterWorkflows, WorkflowStatusFilter } from './workflow-dashboard.model';

@Component({
  selector: 'runloom-workflow-dashboard',
  imports: [
    TableAction,
    CommonModule,
    FormsModule,
    UiIcon,
    WorkflowTransfer,
    WorkflowHistoryDialog,
    WorkflowExamplePicker,
  ],
  templateUrl: './workflow-dashboard.component.html',
  styleUrl: './workflow-dashboard.component.scss',
})
export class WorkflowDashboard {
  @ViewChild(WorkflowExamplePicker) public picker?: WorkflowExamplePicker;
  @Input() public workflows: DefinitionSummary[] = [];
  @Input() public projectName = 'General';
  @Input() public projects: WorkflowProject[] = [];
  @Input() public projectId = 'default';
  @Input() public loading = false;
  @Input() public error = '';
  @Input() public openingId = '';
  @Input() public canCreate = false;
  @Input() public canDelete = false;
  @Input() public busy = false;
  @Input() public showNavigationToggle = false;
  @Input() public navigationExpanded = true;
  @Output() public toggleNavigation = new EventEmitter<void>();
  @Output() public details = new EventEmitter<string>();
  @Output() public create = new EventEmitter<void>();
  @Output() public reload = new EventEmitter<void>();
  @Output() public selectProject = new EventEmitter<string>();
  @Output() public renameProject = new EventEmitter<void>();
  @Output() public example = new EventEmitter<WorkflowExample>();
  @Input() public canImport = false;
  @Output() public shared = new EventEmitter<void>();
  @Output() public deleteWorkflow = new EventEmitter<string>();

  public draftOnly(item: DefinitionSummary): boolean {
    return (
      !item.retired &&
      item.has_draft &&
      !(item.latest_version > 0) &&
      !item.published_versions?.length
    );
  }
  public historyWorkflow?: DefinitionSummary;
  public search = '';
  @Output() public invoice = new EventEmitter<{ group: string; matched: boolean }>();
  public status: WorkflowStatusFilter = 'all';
  public retired = false;

  public get retiredCount(): number {
    return this.workflows.filter((item) => item.retired).length;
  }

  public get tabCount(): number {
    return this.retired ? this.retiredCount : this.workflows.length - this.retiredCount;
  }

  public selectTab(retired: boolean): void {
    if (this.retired !== retired) {
      this.retired = retired;
      this.clearFilters();
    }
  }

  public get hasSharedProject(): boolean {
    return this.projects.some((p) => p.name.toLowerCase() === 'shared');
  }

  public get visibleWorkflows(): DefinitionSummary[] {
    return filterWorkflows(
      this.workflows.filter((item) => !!item.retired === this.retired),
      this.search,
      this.status,
    );
  }

  public get publishedCount(): number {
    return this.workflows.filter((item) => item.latest_version > 0).length;
  }

  public get draftCount(): number {
    return this.workflows.filter((item) => item.has_draft).length;
  }

  public trackWorkflow(_index: number, item: DefinitionSummary): string {
    return item.id;
  }

  public clearFilters(): void {
    this.search = '';
    this.status = 'all';
  }
}

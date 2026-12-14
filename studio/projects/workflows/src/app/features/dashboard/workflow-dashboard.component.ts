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
  imports: [TableAction, CommonModule, FormsModule, UiIcon, WorkflowTransfer, WorkflowHistoryDialog, WorkflowExamplePicker],
  templateUrl: './workflow-dashboard.component.html',
  styleUrl: './workflow-dashboard.component.scss',
})
export class WorkflowDashboard {
  @ViewChild(WorkflowExamplePicker) picker?: WorkflowExamplePicker;
  @Input() workflows: DefinitionSummary[] = [];
  @Input() projectName = 'General';
  @Input() projects: WorkflowProject[] = [];
  @Input() projectId = 'default';
  @Input() showProjectsBack = false;
  @Input() loading = false;
  @Input() error = '';
  @Input() openingId = '';
  @Input() canCreate = false;
  @Input() canDelete = false;
  @Input() busy = false;
  @Input() showNavigationToggle = false;
  @Input() navigationExpanded = true;
  @Output() toggleNavigation = new EventEmitter<void>();
  @Output() details = new EventEmitter<string>();
  @Output() create = new EventEmitter<void>();
  @Output() reload = new EventEmitter<void>();
  @Output() selectProject = new EventEmitter<string>();
  @Output() renameProject = new EventEmitter<void>();
  @Output() example = new EventEmitter<WorkflowExample>();
  @Input() canImport = false;
  @Output() shared = new EventEmitter<void>();
  @Output() backToProjects = new EventEmitter<void>();
  @Output() deleteWorkflow = new EventEmitter<string>();
  draftOnly(item: DefinitionSummary): boolean { return item.has_draft && !(item.latest_version > 0) && !item.published_versions?.length; }
  historyWorkflow?: DefinitionSummary;
  search = '';
  @Output() invoice = new EventEmitter<{group: string, matched: boolean}>();
  status: WorkflowStatusFilter = 'all';
  get hasSharedProject(): boolean { return this.projects.some(p => p.name.toLowerCase() === 'shared'); }
  get visibleWorkflows(): DefinitionSummary[] { return filterWorkflows(this.workflows, this.search, this.status); }
  get publishedCount(): number { return this.workflows.filter(item => item.latest_version > 0).length; }
  get draftCount(): number { return this.workflows.filter(item => item.has_draft).length; }
  trackWorkflow(_index: number, item: DefinitionSummary): string { return item.id; }
  clearFilters(): void { this.search = ''; this.status = 'all'; }
}

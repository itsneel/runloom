import {WorkflowApiService} from '../../core/api/workflow-api.service';
import { WorkflowHistoryDialog } from './workflow-history-dialog.component';
import { WorkflowTransfer } from './workflow-transfer.component';
import { CommonModule } from '@angular/common';
import { Component, inject, signal, EventEmitter, Input, Output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TableAction, UiIcon } from '@runloom/studio-platform';
import { DefinitionSummary, WorkflowProject } from '../../core/models/workflow.types';
import { filterWorkflows, WorkflowStatusFilter } from './workflow-dashboard.model';

@Component({
  selector: 'runloom-workflow-dashboard',
  imports: [TableAction, CommonModule, FormsModule, UiIcon, WorkflowTransfer, WorkflowHistoryDialog],
  templateUrl: './workflow-dashboard.component.html',
  styleUrl: './workflow-dashboard.component.scss',
})
export class WorkflowDashboard {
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
  @Output() example = new EventEmitter<'greeting' | 'review' | 'parallel-subworkflows'>();
  @Input() canImport = false;
  @Output() shared = new EventEmitter<void>();
  @Output() backToProjects = new EventEmitter<void>();
  @Output() deleteWorkflow = new EventEmitter<string>();
  draftOnly(item: DefinitionSummary): boolean { return item.has_draft && !(item.latest_version > 0) && !item.published_versions?.length; }
  historyWorkflow?: DefinitionSummary;
  search = '';
  readonly api=inject(WorkflowApiService);
  @Output() invoice=new EventEmitter<{group:string,matched:boolean}>();
  selectedExample:'review'|'parallel-subworkflows'|'invoice'='review';
  groups=signal<string[]>([]); group=''; matched=false;
  groupStatus=signal(''); groupLoading=signal(false); private request=0;
  async selectExample(kind:typeof this.selectedExample){
    this.selectedExample=kind;const request=++this.request;
    if(kind!=='invoice')return;
    this.groups.set([]);this.group='';this.groupLoading.set(true);this.groupStatus.set('');
    try{
      const names=await this.api.reviewGroups();if(request!==this.request)return;
      this.groups.set(names);this.group=names[0]||'';
      if(!names.length)this.groupStatus.set('Add a reviewer to a group in Review → Team members, then refresh groups.');
    }catch{if(request===this.request)this.groupStatus.set('Review groups could not be loaded.')}
    finally{if(request===this.request)this.groupLoading.set(false)}
  }
  tryExample(){
    if(this.selectedExample==='invoice'){if(this.group)this.invoice.emit({group:this.group,matched:this.matched})}
    else this.example.emit(this.selectedExample);
  }
  status: WorkflowStatusFilter = 'all';
  get hasSharedProject(): boolean { return this.projects.some(p => p.name.toLowerCase() === 'shared'); }
  get visibleWorkflows(): DefinitionSummary[] { return filterWorkflows(this.workflows, this.search, this.status); }
  get publishedCount(): number { return this.workflows.filter(item => item.latest_version > 0).length; }
  get draftCount(): number { return this.workflows.filter(item => item.has_draft).length; }
  trackWorkflow(_index: number, item: DefinitionSummary): string { return item.id; }
  clearFilters(): void { this.search = ''; this.status = 'all'; }
}

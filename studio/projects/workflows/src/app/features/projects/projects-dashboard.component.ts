import { CommonModule } from '@angular/common';
import { Component, EventEmitter, Input, Output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TableAction, UiIcon } from '@runloom/studio-platform';
import { DefinitionSummary, WorkflowProject } from '../../core/models/workflow.types';

@Component({
  selector: 'runloom-projects-dashboard',
  imports: [TableAction, CommonModule, FormsModule, UiIcon],
  templateUrl: './projects-dashboard.component.html',
  styleUrl: './projects-dashboard.component.scss',
})
export class ProjectsDashboard {
  @Input() public projects: WorkflowProject[] = [];
  @Input() public workflows: DefinitionSummary[] = [];
  @Input() public loading = false;
  @Input() public error = '';
  @Input() public busy = false;
  @Input() public canEdit = false;
  @Input() public showNavigationToggle = false;
  @Input() public navigationExpanded = true;
  @Output() public toggleNavigation = new EventEmitter<void>();
  @Output() public openProject = new EventEmitter<string>();
  @Output() public create = new EventEmitter<void>();
  @Output() public rename = new EventEmitter<string>();
  @Output() public deleteProject = new EventEmitter<string>();
  @Output() public reload = new EventEmitter<void>();
  public search = '';

  public trackProject(_index: number, project: WorkflowProject): string {
    return project.id;
  }

  public get visibleProjects(): WorkflowProject[] {
    const query = this.search.trim().toLowerCase();
    return this.projects
      .filter((project) => `${project.name} ${project.id}`.toLowerCase().includes(query))
      .sort((a, b) => a.name.localeCompare(b.name));
  }

  public count(id: string): number {
    return this.workflows.filter((workflow) => (workflow.project_id ?? 'default') === id).length;
  }
}

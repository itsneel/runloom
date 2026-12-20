import { ActivatedRouteSnapshot, Routes } from '@angular/router';
import { WorkspacePage } from '../layout/workspace-page/workspace-page.component';
import { managementPaths } from './workspace-paths';
import { confirmManagementTabExit, confirmWorkspaceExit } from './workspace-exit.guard';

export const routes: Routes = [
  {
    path: 'account',
    data: { application: 'account' },
    loadComponent: () =>
      import('../features/account/account.component').then((m) => m.AccountComponent),
    canDeactivate: [
      (component: import('../features/account/account.component').AccountComponent) =>
        component.canLeave(),
    ],
  },
  {
    path: 'operations',
    component: WorkspacePage,
    data: { application: 'management', section: 'operations' },
    canDeactivate: [confirmWorkspaceExit],
  },
  {
    path: 'mcp',
    data: { application: 'mcp' },
    loadComponent: () => import('../features/mcp/mcp.component').then((m) => m.McpComponent),
  },
  { path: 'platform', pathMatch: 'full', redirectTo: 'platform/health' },
  {
    path: 'platform/:section',
    component: WorkspacePage,
    data: { application: 'platform' },
    canDeactivate: [confirmWorkspaceExit],
  },
  { path: '', pathMatch: 'full', redirectTo: 'workflows' },
  {
    path: 'workflows/projects/:projectId',
    component: WorkspacePage,
    data: { application: 'workflows' },
    canDeactivate: [confirmWorkspaceExit],
    runGuardsAndResolvers: 'always',
  },
  {
    path: 'workflows/definitions/:workflowId',
    component: WorkspacePage,
    data: { application: 'workflows' },
    canDeactivate: [confirmWorkspaceExit],
    runGuardsAndResolvers: 'always',
  },
  {
    path: 'workflows/projects',
    component: WorkspacePage,
    data: { application: 'workflows', view: 'projects' },
    canDeactivate: [confirmWorkspaceExit],
  },
  {
    path: 'workflows',
    component: WorkspacePage,
    data: { application: 'workflows' },
    canDeactivate: [confirmWorkspaceExit],
  },
  {
    path: 'management',
    component: WorkspacePage,
    data: { application: 'management' },
    canDeactivate: [confirmWorkspaceExit],
    canActivateChild: [confirmManagementTabExit],
    children: [
      { path: '', pathMatch: 'full', redirectTo: 'teams' },
      {
        path: managementPaths.runs + '/:runId',
        children: [],
        data: { application: 'management', section: 'runs' },
      },
      ...Object.entries(managementPaths).map(([section, path]) => ({
        path,
        children: [],
        runGuardsAndResolvers: (prev: ActivatedRouteSnapshot, next: ActivatedRouteSnapshot) =>
          prev.queryParamMap.has('focus') || next.queryParamMap.has('focus'),
        data: { application: 'management', section },
      })),
      { path: '**', redirectTo: 'teams' },
    ],
  },
  { path: '**', redirectTo: 'workflows' },
];

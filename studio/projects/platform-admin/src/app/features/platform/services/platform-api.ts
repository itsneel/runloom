import { inject, Injectable } from '@angular/core';
import { AuthService } from '@runloom/studio-platform';

export interface Page<T> {
  items: T[];
  total: number;
  offset: number;
  limit: number;
}
export interface OrganizationMetadata {
  id: string;
  name: string;
  team_count: number;
  member_count: number;
  parent_id?: string;
  deletion_child_count?: number;
  can_delete?: boolean;
  deletion_pending?: boolean;
  deletion_running?: boolean;
  child_count: number;
  child_limit?: OrganizationChildPolicy;
}
export interface OrganizationSettings {
  max_children: number;
  maximum: number;
  creation_policy: 'restricted' | 'open' | 'locked';
}
export interface OrganizationChildPolicy {
  max_children: number;
  default_max_children: number;
  override: number | null;
  maximum: number;
}
export interface StaffMember {
  id: string;
  email: string;
  name: string;
  role: string;
}
export interface PlatformEvent {
  actor: string;
  target: string;
  action: string;
  role: string;
  previous_role: string;
  reason: string;
  created_at: string;
}
export interface ServiceStatus {
  service: string;
  status: string;
  detail: string;
  latency_ms: number;
}
export interface Health {
  items: ServiceStatus[];
  checked_at: string;
}

export interface SystemSchedule {
  id: string;
  team_id: string;
  team: string;
  organization: string;
  paused: boolean;
  interval_seconds: number;
  last_at?: string;
  last_status?: string;
  next_at?: string;
}
export interface SystemSchedules {
  items: SystemSchedule[];
  offset: number;
  limit: number;
  total_teams: number;
  unavailable: number;
}
export interface SystemRun {
  execution_id: string;
  run_id: string;
  started_at: string;
  closed_at?: string;
  status: string;
  attempts?: number;
  counts?: { scanned: number; reconciled: number; skipped: number };
  error_code?: string;
}
export interface SystemHistory {
  items: SystemRun[];
  next_before?: string;
}

@Injectable({ providedIn: 'root' })
export class PlatformApi {
  private readonly auth = inject(AuthService);

  public list<T>(kind: string, offset: number): Promise<Page<T>> {
    return this.auth.request('/api/v1/platform/' + kind + '?limit=25&offset=' + offset);
  }

  public systemSchedules(offset: number): Promise<SystemSchedules> {
    return this.auth.request('/api/v1/platform/system-workflows?offset=' + offset);
  }

  public systemRuns(team: string, window: string, before?: string): Promise<SystemHistory> {
    const query =
      '?window=' +
      encodeURIComponent(window) +
      (before ? '&before=' + encodeURIComponent(before) : '');
    return this.auth.request(
      '/api/v1/platform/system-workflows/' + encodeURIComponent(team) + '/runs' + query,
    );
  }

  public health(): Promise<Health> {
    return this.auth.request('/api/v1/platform/health');
  }

  public organizationSettings(
    settings?: Omit<OrganizationSettings, 'maximum'>,
  ): Promise<OrganizationSettings> {
    return this.auth.request(
      '/api/v1/platform/organization-settings',
      settings,
      settings === undefined ? 'GET' : 'PUT',
    );
  }

  public provisionOrganization(name: string, ownerEmail: string): Promise<{ id: string }> {
    return this.auth.request(
      '/api/v1/platform/organizations',
      { name, owner_email: ownerEmail },
      'POST',
    );
  }

  public deleteOrganization(
    id: string,
    confirmation: string,
    reason: string,
  ): Promise<{ status: 'pending' | 'deleted' }> {
    return this.auth.request(
      '/api/v1/platform/organizations/' + encodeURIComponent(id) + '/deletion',
      { confirm_id: confirmation, reason },
      'POST',
    );
  }

  public organizationLimit(id: string, maxChildren?: number): Promise<OrganizationChildPolicy> {
    return this.auth.request(
      '/api/v1/platform/organizations/' + encodeURIComponent(id) + '/child-limit',
      maxChildren === undefined ? undefined : { max_children: maxChildren },
      maxChildren === undefined ? 'DELETE' : 'PUT',
    );
  }

  public assign(email: string, role: string, reason: string): Promise<unknown> {
    return this.auth.request('/api/v1/platform/staff', { email, role, reason }, 'PUT');
  }
}

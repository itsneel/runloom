import { CommonModule } from '@angular/common';
import { Component, DestroyRef, ElementRef, ViewChild, inject, Input, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { AuthService, Notice } from '@runloom/studio-platform';
import { PlatformAccess } from '../../core/api/platform-access.service';
import { OrganizationSettings, PlatformApi } from './services/platform-api';
import { PlatformConsoleState } from './state/platform-console';
import { OrganizationDeletion } from './components/organization-deletion/organization-deletion.component';
import { OrganizationLimit } from './components/organization-limit/organization-limit.component';
import { SystemWorkflows } from './components/system-workflows/system-workflows.component';
import { WorkflowStorage } from './components/workflow-storage/workflow-storage.component';
import { PlatformNavigation } from './components/platform-navigation/platform-navigation.component';

@Component({
  selector: 'runloom-platform-console',
  imports: [
    CommonModule,
    FormsModule,
    Notice,
    OrganizationDeletion,
    OrganizationLimit,
    PlatformNavigation,
    WorkflowStorage,
    SystemWorkflows,
  ],
  templateUrl: './platform-console.component.html',
  styleUrl: './platform-console.component.scss',
})
export class PlatformConsole {
  public readonly access = inject(PlatformAccess);
  public readonly auth = inject(AuthService);
  private readonly api = inject(PlatformApi);
  public readonly state = new PlatformConsoleState(this.api);
  public readonly section = signal('health');
  @ViewChild('content') public content?: ElementRef<HTMLElement>;
  public navigationOpen = false;

  public get pageTitle(): string {
    return (
      this.sections.find((section) => section.id === this.section())?.label || 'Platform console'
    );
  }

  @Input() public set platformSection(value: string) {
    this.section.set(value || 'health');
    this.state.clear();
    this.content?.nativeElement.scrollTo(0, 0);
    void this.refresh();
  }
  public readonly loadingAccess = signal(true);
  public readonly saving = signal(false);
  public email = '';
  public role = 'platform_staff';
  public reason = '';
  public maxChildren = 2;
  public creationPolicy: OrganizationSettings['creation_policy'] = 'restricted';
  public organizationName = '';
  public ownerEmail = '';
  private generation = 0;
  public readonly sections = [
    { id: 'health', label: 'System health', permission: 'platform.health.read', icon: 'monitor' },
    {
      id: 'system-workflows',
      label: 'System workflows',
      permission: 'platform.system-workflows.read',
      icon: 'calendar',
    },
    {
      id: 'organizations',
      label: 'Organizations',
      permission: 'platform.organizations.read',
      icon: 'building',
    },
    { id: 'staff', label: 'Staff & access', permission: 'platform.staff.manage', icon: 'team' },
    {
      id: 'storage',
      label: 'Workflow storage',
      permission: 'platform.storage.manage',
      icon: 'database',
    },
    { id: 'audit', label: 'Platform audit', permission: 'platform.audit.read', icon: 'shield' },
  ];

  public constructor() {
    const timer = setInterval(() => {
      if (this.section() === 'health' && !document.hidden && !this.state.busy())
        void this.refresh();
    }, 30000);
    inject(DestroyRef).onDestroy(() => {
      this.generation++;
      this.state.clear();
      clearInterval(timer);
    });
  }

  public allowed(): boolean {
    return this.sections.some((s) => s.id === this.section() && this.access.can(s.permission));
  }

  public async refresh(offset = 0): Promise<void> {
    const generation = ++this.generation;
    try {
      await this.access.refresh();
      if (generation !== this.generation) return;
      if (this.section() === 'storage' || this.section() === 'system-workflows') return;
      if (this.allowed()) {
        await this.state.load(
          this.section(),
          offset,
          this.access.can('platform.organizations.configure'),
        );
        const settings = this.state.organizationSettings();
        if (generation === this.generation && settings) {
          this.maxChildren = settings.max_children;
          this.creationPolicy = settings.creation_policy;
        }
      } else this.state.clear();
    } catch (error) {
      if (generation === this.generation) {
        this.state.clear();
        this.state.error.set((error as Error).message);
      }
    } finally {
      if (generation === this.generation) this.loadingAccess.set(false);
    }
  }

  public async verify(): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    try {
      await this.access.verify();
    } catch {
      this.state.error.set('Verification could not start. Try again or contact your operator.');
      this.saving.set(false);
    }
  }

  public async save(): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    this.state.error.set('');
    this.state.notice.set('');
    try {
      await this.api.assign(this.email.trim(), this.role, this.reason.trim());
      this.email = '';
      this.reason = '';
      this.state.notice.set('Platform access updated. Organization permissions were not changed.');
      await this.refresh();
    } catch (error) {
      this.state.error.set((error as Error).message);
    } finally {
      this.saving.set(false);
    }
  }

  public async saveOrganizationSettings(): Promise<void> {
    if (this.saving() || !this.access.can('platform.organizations.configure')) return;
    this.saving.set(true);
    this.state.error.set('');
    this.state.notice.set('');
    try {
      if (!Number.isInteger(this.maxChildren) || this.maxChildren < 0 || this.maxChildren > 10)
        throw new Error('Choose a whole number from 0 to 10 children per parent.');
      const settings = await this.api.organizationSettings({
        max_children: this.maxChildren,
        creation_policy: this.creationPolicy,
      });
      this.state.organizationSettings.set(settings);
      this.state.notice.set('Organization policy saved. Organization overrides are preserved.');
      await this.refresh(this.state.offset());
    } catch (error) {
      this.state.error.set((error as Error).message);
    } finally {
      this.saving.set(false);
    }
  }

  public async provisionOrganization(): Promise<void> {
    if (
      this.saving() ||
      !this.access.can('platform.organizations.configure') ||
      !this.state.organizationSettings() ||
      this.state.organizationSettings()?.creation_policy === 'locked'
    )
      return;
    this.saving.set(true);
    this.state.error.set('');
    this.state.notice.set('');
    try {
      await this.api.provisionOrganization(this.organizationName.trim(), this.ownerEmail.trim());
      this.organizationName = '';
      this.ownerEmail = '';
      this.state.notice.set('Organization created. The owner can refresh Studio to see it.');
      await this.refresh();
    } catch (error) {
      this.state.error.set((error as Error).message);
    } finally {
      this.saving.set(false);
    }
  }

  public async deletionChanged(result: { status: string; error?: string }): Promise<void> {
    this.state.notice.set('');
    const offset = this.state.offset();
    await this.refresh(
      result.status === 'deleted' && this.state.organizations().length === 1
        ? Math.max(0, offset - 25)
        : offset,
    );
    if (this.section() !== 'organizations' || this.state.error()) return;
    if (result.error) this.state.error.set(result.error);
    else
      this.state.notice.set(
        result.status === 'deleted'
          ? 'Organization removed. Temporal may still be clearing execution history.'
          : 'Deletion started. Refresh the directory to check progress.',
      );
  }

  public async organizationLimitSaved(): Promise<void> {
    this.state.notice.set('Organization child limit saved. Existing children are preserved.');
    await this.refresh(this.state.offset());
  }
}

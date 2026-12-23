import { signal } from '@angular/core';
import {
  Health,
  OrganizationMetadata,
  OrganizationSettings,
  PlatformApi,
  PlatformEvent,
  StaffMember,
} from '../services/platform-api';

export class PlatformConsoleState {
  public readonly busy = signal(false);
  public readonly error = signal('');
  public readonly notice = signal('');
  public readonly organizations = signal<OrganizationMetadata[]>([]);
  public readonly staff = signal<StaffMember[]>([]);
  public readonly events = signal<PlatformEvent[]>([]);
  public readonly health = signal<Health | undefined>(undefined);
  public readonly total = signal(0);
  public readonly offset = signal(0);
  public readonly organizationSettings = signal<OrganizationSettings | undefined>(undefined);
  private generation = 0;

  public constructor(private readonly api: PlatformApi) {}

  public clear(): void {
    this.generation++;
    this.error.set('');
    this.notice.set('');
    this.organizations.set([]);
    this.staff.set([]);
    this.events.set([]);
    this.health.set(undefined);
    this.total.set(0);
    this.busy.set(false);
    this.organizationSettings.set(undefined);
  }

  public async load(section: string, offset = 0, configureOrganizations = false): Promise<void> {
    const generation = ++this.generation;
    this.busy.set(true);
    this.error.set('');
    this.offset.set(offset);
    try {
      if (section === 'health') {
        const data = await this.api.health();
        if (generation === this.generation) this.health.set(data);
      } else {
        const data = await this.api.list<OrganizationMetadata | StaffMember | PlatformEvent>(
          section,
          offset,
        );
        if (generation !== this.generation) return;
        this.total.set(data.total);
        if (section === 'organizations')
          this.organizations.set(data.items as OrganizationMetadata[]);
        if (section === 'staff') this.staff.set(data.items as StaffMember[]);
        if (section === 'audit') this.events.set(data.items as PlatformEvent[]);
        if (section === 'organizations' && configureOrganizations) {
          const settings = await this.api.organizationSettings();
          if (generation === this.generation) this.organizationSettings.set(settings);
        }
      }
    } catch (error) {
      if (generation !== this.generation) return;
      this.organizations.set([]);
      this.staff.set([]);
      this.events.set([]);
      this.health.set(undefined);
      this.organizationSettings.set(undefined);
      this.error.set((error as Error).message || 'Unable to load platform information.');
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }
}

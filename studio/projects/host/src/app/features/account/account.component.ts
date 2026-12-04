import { DatePipe } from '@angular/common';
import { Component, HostListener, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { AccountSettings } from '../../core/config/account-settings.service';
import { AuthService, injectDialogs } from '@runloom/studio-platform';
import { AccountDetails, AccountDevice, AccountProvider } from './services/account-provider';

type Section = 'Overview' | 'Security' | 'Sessions' | 'My access';

@Component({
  selector: 'runloom-account',
  imports: [DatePipe, FormsModule, RouterLink],
  templateUrl: './account.component.html',
  styleUrl: './account.component.scss',
})
export class AccountComponent {
  readonly auth = inject(AuthService);
  readonly accountSettings = inject(AccountSettings);
  readonly provider = inject(AccountProvider);
  private readonly dialogs = injectDialogs();
  readonly sections: Section[] = ['Overview', 'Security', 'Sessions', 'My access'];
  readonly section = signal<Section>('Overview');
  readonly account = signal<AccountDetails | null>(null);
  readonly devices = signal<AccountDevice[]>([]);
  readonly sessions = computed(() => this.devices().flatMap(device =>
    device.sessions.map(session => ({ ...session, os: device.os }))));
  readonly currentSession = computed(() => this.sessions().find(s => s.current));
  readonly hasOtherSessions = computed(() => this.sessions().some(s => !s.current));
  async recover(): Promise<void> {
    if (await this.canLeave()) { this.resetFields(); this.auth.forgotPassword(); }
  }
  readonly loadingProfile = signal(true);
  readonly loadingSessions = signal(false);
  readonly busy = signal(false);
  readonly profileError = signal('');
  readonly sessionError = signal('');
  readonly notice = signal('');
  readonly password = signal<{ local: boolean; created?: number } | undefined>(undefined);
  firstName = '';
  lastName = '';

  constructor() {
    void this.loadProfile();
    void this.loadSessions();
    void this.provider.passwordInfo().then(p => this.password.set(p)).catch(() => {});
  }

  get changed(): boolean {
    const a = this.account();
    return !!a && ((a.firstName ?? '') !== this.firstName || (a.lastName ?? '') !== this.lastName);
  }

  attribute(name: string) {
    return this.account()?.userProfileMetadata?.attributes.find(a => a.name === name);
  }

  @HostListener('window:beforeunload', ['$event'])
  beforeUnload(event: BeforeUnloadEvent): void {
    if (this.changed) { event.preventDefault(); event.returnValue = ''; }
  }

  async canLeave(): Promise<boolean> {
    if (this.busy()) return false;
    if (!this.changed) return true;
    return this.dialogs.confirm('Leave without saving your name changes?', {
      title: 'Discard account changes?', confirmText: 'Discard changes', cancelText: 'Keep editing',
    });
  }

  async canLeaveForLogout(): Promise<boolean> {
    if (!(await this.canLeave())) return false;
    this.resetFields();
    return true;
  }

  async select(section: Section): Promise<void> {
    if (section === this.section() || !(await this.canLeave())) return;
    this.resetFields();
    this.notice.set('');
    this.section.set(section);
    if (section === 'Sessions') await this.loadSessions();
  }

  private resetFields(): void {
    this.firstName = this.account()?.firstName ?? '';
    this.lastName = this.account()?.lastName ?? '';
  }

  async loadProfile(): Promise<void> {
    this.loadingProfile.set(true);
    this.profileError.set('');
    try {
      this.account.set(await this.provider.details());
      this.resetFields();
    } catch {
      this.profileError.set('Studio could not load your provider profile. You can open it directly.');
    } finally { this.loadingProfile.set(false); }
  }

  async save(): Promise<void> {
    const a = this.account();
    if (!a || !this.changed || this.busy()) return;
    this.busy.set(true);
    this.profileError.set('');
    this.notice.set('');
    try {
      await this.provider.saveName(a, this.firstName, this.lastName);
      this.account.set({ ...a, firstName: this.firstName, lastName: this.lastName });
      const name = [this.firstName, this.lastName].filter(Boolean).join(' ');
      this.auth.profile.update(profile => profile ? { ...profile, user: { ...profile.user, name } } : profile);
      this.notice.set('Name saved.');
    } catch {
      this.profileError.set('Your name could not be saved. Check the fields or edit your profile at your sign-in provider.');
    } finally { this.busy.set(false); }
  }

  async loadSessions(): Promise<void> {
    if (this.loadingSessions()) return;
    this.loadingSessions.set(true);
    this.sessionError.set('');
    try { this.devices.set(await this.provider.devices()); }
    catch {
      this.devices.set([]);
      this.sessionError.set('Studio could not load your sessions. You can manage them at your sign-in provider.');
    } finally { this.loadingSessions.set(false); }
  }

  async signOut(id?: string): Promise<void> {
    if (this.busy() || this.loadingSessions()) return;
    const session = this.sessions().find(s => s.id === id);
    if (id && !session) return;
    if (!await this.dialogs.confirm(id ? 'End this sign-in session?' : 'Sign out every other device and keep this session open?', {
      title: id ? 'Sign out this session?' : 'Sign out other sessions?', confirmText: 'Sign out',
    })) return;
    this.busy.set(true);
    this.notice.set('');
    this.sessionError.set('');
    try {
      if (session?.current) { await this.auth.logout(); return; }
      await this.provider.signOutOtherSessions(id);
      await this.loadSessions();
      this.notice.set(id ? 'Session signed out.' : 'Other sessions signed out.');
    } catch { this.sessionError.set('Sign-out failed. Refresh sessions and try again.'); }
    finally { this.busy.set(false); }
  }
}

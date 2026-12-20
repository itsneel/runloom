import { SpotlightFocus } from '../../shared/spotlight-target';
import { ReviewGroups } from '../../features/review-groups/review-groups.component';
import { Webhooks } from '../../features/webhooks/webhooks.component';
import { FieldValidation } from '../../shared/forms/field-validation.directive';
import { CommonModule } from '@angular/common';
import {
  ChangeDetectorRef,
  Component,
  Input,
  OnChanges,
  OnDestroy,
  ViewChild,
  inject,
  afterNextRender,
  Injector,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  TableAction,
  AuthService,
  Member,
  ManagementSection,
  WorkspaceBridge,
  injectDialogs,
  Notice,
  UiIcon,
} from '@runloom/studio-platform';
import { ServiceAccounts } from '../../features/service-accounts/service-accounts.component';
import { WorkflowVariables } from '../../features/environment/workflow-variables.component';
import { WorkflowSecrets } from '../../features/secrets/workflow-secrets.component';
import { Connections } from '../../features/connections/connections.component';
import { CostAnalytics } from '../../features/analytics/cost-analytics.component';
import { BudgetPolicies } from '../../features/budgets/budget-policies.component';
import { PromptLibrary } from '../../features/prompts/prompt-library.component';
import { OperationsComponent } from '../../features/operations/operations.component';
import { RunHistoryDashboard } from '../../features/runs/run-history.component';
import { Schedules } from '../../features/schedules/schedules.component';
import { Organizations } from '../../features/organizations/organizations.component';

type TeamMember = Member & { inherited?: boolean };

@Component({
  selector: 'runloom-management',
  providers: [SpotlightFocus],
  imports: [
    FieldValidation,
    ReviewGroups,
    TableAction,
    CommonModule,
    FormsModule,
    ServiceAccounts,
    WorkflowSecrets,
    WorkflowVariables,
    Connections,
    Webhooks,
    CostAnalytics,
    BudgetPolicies,
    Notice,
    UiIcon,
    PromptLibrary,
    OperationsComponent,
    RunHistoryDashboard,
    Schedules,
    Organizations,
  ],
  templateUrl: './management-shell.component.html',
  styleUrl: './management-shell.component.scss',
})
export class Management implements OnChanges, OnDestroy {
  @Input() public managementSection: ManagementSection | 'webhooks' | 'operations' = 'teams';
  @Input() public orgId = '';
  @Input() public teamId = '';
  public readonly teamTabs = [
    { id: 'studio-members', label: 'Studio members' },
    { id: 'review-groups', label: 'Review groups' },
    { id: 'review-members', label: 'Review members' },
  ] as const;
  public teamTab: 'studio-members' | 'review-groups' | 'review-members' = 'studio-members';
  public configurationView: 'secrets' | 'variables' = inject(SpotlightFocus).id?.('variable')
    ? 'variables'
    : 'secrets';
  @ViewChild(WorkflowSecrets) private secrets?: WorkflowSecrets;
  @ViewChild(Connections) private connections?: Connections;
  @ViewChild(BudgetPolicies) private budgets?: BudgetPolicies;
  @ViewChild(ServiceAccounts) private accounts?: ServiceAccounts;
  @ViewChild(PromptLibrary) private prompts?: PromptLibrary;
  @ViewChild(Schedules) private schedules?: Schedules;
  @ViewChild(Organizations) private organizations?: Organizations;
  @ViewChild(RunHistoryDashboard) private runs?: RunHistoryDashboard;
  private readonly injector = inject(Injector);
  public readonly auth = inject(AuthService);
  private readonly bridge = inject(WorkspaceBridge);
  private readonly cd = inject(ChangeDetectorRef);
  private readonly dialogs = injectDialogs();
  public readonly manage = true;
  public busy = false;
  public memberSearch = '';
  private membersGeneration = 0;
  public error = '';
  public notice = '';
  public teamName = '';
  public teamRename?: { org: string; team: string; original: string; name: string };
  public orgEmail = '';
  public teamEmail = '';
  public candidateSearch = '';
  public candidateError = '';
  public bulkRole = 'viewer';
  public candidates: string[] = [];
  public selectedEmails = new Set<string>();
  public orgRole = 'member';
  public teamRole = 'viewer';
  public orgMembers: Member[] = [];
  public teamMembers: TeamMember[] = [];

  public get pageTitle(): string {
    return {
      teams: 'Teams & access',
      organization: 'Organization',
      accounts: 'Service accounts',
      secrets: 'Secrets and variables',
      connections: 'Connections',
      webhooks: 'Webhooks',
      analytics: 'Cost analytics',
      budgets: 'Soft and Hard Limit Policies',
      prompts: 'Prompt library',
      operations: 'Operations',
      runs: 'Workflow run history',
      schedules: 'Workflow schedules',
    }[this.managementSection];
  }

  public ngOnChanges(): void {
    this.teamRename = undefined;
    this.selectedEmails.clear();
    this.candidateSearch = '';
    this.bulkRole = 'viewer';
    this.memberSearch = '';
    this.error = '';
    this.notice = '';
    void this.loadMembers();
  }

  public ngOnDestroy(): void {
    this.membersGeneration++;
  }

  public async selectTeam(id: string): Promise<void> {
    await this.bridge.host?.selectTeam(id);
  }

  public switchConfigurationTab(event: KeyboardEvent): void {
    const tabs = Array.from(
      (event.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('[role="tab"]'),
    );
    const at = tabs.indexOf(event.target as HTMLButtonElement);
    if (at < 0) return;
    let next: HTMLButtonElement;
    switch (event.key) {
      case 'ArrowLeft':
        next = tabs[(at + tabs.length - 1) % tabs.length];
        break;
      case 'ArrowRight':
        next = tabs[(at + 1) % tabs.length];
        break;
      case 'Home':
        next = tabs[0];
        break;
      case 'End':
        next = tabs[tabs.length - 1];
        break;
      default:
        return;
    }
    event.preventDefault();
    next.click();
    next.focus();
  }

  public async openManagement(section: ManagementSection): Promise<void> {
    await this.bridge.host?.openManagement(section);
  }

  public async openScheduledRun(id: string): Promise<void> {
    const team = this.teamId;
    await this.bridge.host?.openManagement('runs');
    afterNextRender(
      () => {
        if (this.managementSection === 'runs' && this.teamId === team) void this.runs?.open(id);
      },
      { injector: this.injector },
    );
  }

  public async confirmDiscard(): Promise<boolean> {
    const draft = this.teamRename;
    if (
      draft &&
      draft.name.trim() !== draft.original &&
      !(await this.dialogs.confirm('Leave without saving the team name?', {
        title: 'Discard team name change?',
        confirmText: 'Discard changes',
        cancelText: 'Keep editing',
      }))
    )
      return false;
    if (this.organizations && !(await this.organizations.confirmDiscard())) return false;
    if (this.connections && !(await this.connections.confirmDiscard())) return false;
    if (this.schedules && !(await this.schedules.confirmDiscard())) return false;
    if (this.prompts && !(await this.prompts.confirmDiscard())) return false;
    if (this.budgets && !(await this.budgets.confirmDiscard())) return false;
    if (this.secrets && !(await this.secrets.confirmDiscard())) return false;
    return !this.accounts || (await this.accounts.confirmDiscard());
  }

  private confirmManagementDiscard(): Promise<boolean> {
    return this.confirmDiscard();
  }

  public async withConfirmedExit(action: () => Promise<void>): Promise<void> {
    const organizationExit = () =>
      this.organizations ? this.organizations.withConfirmedExit(action) : action();

    const connectionExit = () =>
      this.connections ? this.connections.withConfirmedExit(organizationExit) : organizationExit();

    const scheduleExit = () =>
      this.schedules ? this.schedules.withConfirmedExit(connectionExit) : connectionExit();

    const promptExit = () =>
      this.prompts ? this.prompts.withConfirmedExit(scheduleExit) : scheduleExit();

    const accountExit = () =>
      this.accounts ? this.accounts.withConfirmedExit(promptExit) : promptExit();

    const budgetExit = () =>
      this.budgets ? this.budgets.withConfirmedExit(accountExit) : accountExit();
    await (this.secrets ? this.secrets.withConfirmedExit(budgetExit) : budgetExit());
  }

  public get shownOrgMembers(): Member[] {
    return this.orgMembers.filter((m) =>
      m.email.toLowerCase().includes(this.memberSearch.toLowerCase()),
    );
  }

  public get shownTeamMembers(): TeamMember[] {
    return this.teamMembers.filter((m) =>
      m.email.toLowerCase().includes(this.memberSearch.toLowerCase()),
    );
  }

  public initials(value: string): string {
    return value.trim().slice(0, 2).toUpperCase();
  }

  public async action(work: () => Promise<unknown>): Promise<void> {
    this.busy = true;
    this.error = '';
    this.notice = '';
    try {
      await work();
    } catch (error) {
      this.error = (error as Error).message || 'The change could not be saved.';
    } finally {
      this.busy = false;
      this.cd.markForCheck();
    }
  }

  public async loadMembers(): Promise<void> {
    const generation = ++this.membersGeneration;
    this.orgMembers = [];
    this.teamMembers = [];
    this.candidates = [];
    this.candidateError = '';
    if (
      this.manage &&
      [
        'analytics',
        'budgets',
        'prompts',
        'operations',
        'runs',
        'schedules',
        'connections',
        'webhooks',
      ].includes(this.managementSection)
    ) {
      this.busy = false;
      return;
    }
    if (!this.manage && this.auth.team()) return;
    const orgPath = this.orgPath(),
      teamPath = this.teamPath();
    this.busy = true;
    try {
      const [orgMembers, teamMembers, candidates] = await Promise.all([
        this.auth.orgAdmin()
          ? this.auth.request<Member[]>(orgPath + '/members')
          : Promise.resolve([]),
        this.auth.team()
          ? this.auth.request<TeamMember[]>(teamPath + '/members')
          : Promise.resolve([]),
        this.managementSection === 'teams' && this.auth.teamAdmin()
          ? this.auth.request<{ emails: string[] }>(teamPath + '/member-candidates').catch(() => {
              if (generation === this.membersGeneration)
                this.candidateError = 'Could not load eligible members.';
              return { emails: [] };
            })
          : Promise.resolve({ emails: [] }),
      ]);
      if (generation === this.membersGeneration) {
        this.orgMembers = orgMembers;
        this.teamMembers = teamMembers;
        this.candidates = candidates.emails ?? [];
        this.selectedEmails = new Set(
          this.candidates.filter((email) => this.selectedEmails.has(email)),
        );
      }
    } catch (error) {
      if (generation === this.membersGeneration)
        this.error = (error as Error).message || 'Unable to load members.';
    } finally {
      if (generation === this.membersGeneration) this.busy = false;
      this.cd.markForCheck();
    }
  }

  private orgPath(): string {
    return '/api/v1/studio/orgs/' + this.auth.organizationId();
  }

  private teamPath(): string {
    return this.orgPath() + '/teams/' + this.auth.teamId();
  }

  public beginRename(): void {
    const team = this.auth.team();
    if (!team || !this.auth.teamAdmin()) return;
    this.teamRename = {
      org: this.auth.organizationId(),
      team: team.id,
      original: team.name,
      name: team.name,
    };
  }

  public async renameTeam(): Promise<void> {
    const draft = this.teamRename;
    const name = draft?.name.trim();
    if (
      !draft ||
      !name ||
      name === draft.original ||
      this.busy ||
      !this.auth.teamAdmin() ||
      draft.org !== this.auth.organizationId() ||
      draft.team !== this.auth.teamId()
    )
      return;
    const path = this.teamPath();
    await this.action(async () => {
      await this.auth.request(path, { name }, 'PATCH');
      await this.auth.refresh();
      if (this.teamRename === draft) {
        this.teamRename = undefined;
        this.notice = 'Team name updated.';
      }
    });
  }

  public async createTeam(): Promise<void> {
    if (!(await this.confirmManagementDiscard())) return;
    await this.action(async () => {
      const team = await this.auth.request<{ id: string }>(this.orgPath() + '/teams', {
        name: this.teamName,
      });
      await this.auth.refresh();
      this.auth.selectTeam(team.id);
      this.teamName = '';
      this.notice = 'Team created. Add members below to get started.';
    });
    if (!this.error) await this.loadMembers();
  }

  public get shownCandidates(): string[] {
    const search = this.candidateSearch.trim().toLowerCase();
    return this.candidates.filter((email) => email.includes(search));
  }

  public toggleCandidate(email: string): void {
    if (this.selectedEmails.has(email)) this.selectedEmails.delete(email);
    else if (this.selectedEmails.size < 100) this.selectedEmails.add(email);
  }

  public async addSelectedMembers(): Promise<void> {
    if (this.busy || !this.auth.teamAdmin() || !this.selectedEmails.size) return;
    const path = this.teamPath();
    const emails = [...this.selectedEmails];
    await this.action(async () => {
      const result = await this.auth.request<{ added: number }>(path + '/members/bulk', {
        emails,
        role: this.bulkRole,
      });
      if (path !== this.teamPath()) return;
      this.selectedEmails.clear();
      this.notice = result.added
        ? `Added ${result.added} to the team. Invitation emails queued.`
        : 'The selected people already have access.';
      await this.loadMembers();
    });
  }

  public async saveMember(team: boolean, email: string, role: string): Promise<void> {
    await this.action(async () => {
      await this.auth.request((team ? this.teamPath() : this.orgPath()) + '/members', {
        email,
        role,
      });
      await this.auth.refresh();
      this.orgEmail = '';
      this.teamEmail = '';
      this.notice = team ? 'Team membership saved.' : 'Organization membership saved.';
    });
    if (!this.error) await this.loadMembers();
  }

  public async removeMember(team: boolean, email: string): Promise<void> {
    const path =
      (team ? this.teamPath() : this.orgPath()) + '/members/' + encodeURIComponent(email);
    if (
      !(await this.dialogs.confirm(
        'Remove ' + email + ' from this ' + (team ? 'team' : 'organization') + '?',
        { title: 'Remove member?', confirmText: 'Remove member', danger: true },
      ))
    )
      return;
    await this.action(async () => {
      await this.auth.request(path, undefined, 'DELETE');
      await this.auth.refresh();
    });
    if (!this.error) await this.loadMembers();
  }
}

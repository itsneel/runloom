import {
  Component,
  computed,
  ElementRef,
  HostListener,
  OnInit,
  signal,
  ViewChild,
} from '@angular/core';
import {
  ThemePicker,
  UiIcon,
  ReviewFields,
  reviewVisible,
  reviewValues,
  reviewActions,
  reviewActionLabels,
  type ReviewForm,
  type ReviewField,
  type ReviewAnswers,
} from '@runloom/studio-platform';
import { DatePipe, NgTemplateOutlet } from '@angular/common';
import { ReviewBoard, type BoardItem } from './review-board';
import { ReviewGroupTable } from './review-group-table';
import { ReviewReport } from './review-report';
import { ReviewHistory } from './review-history';
import { ReviewSession } from './review-session';

interface Team {
  groups?: string[];
  id: string;
  name: string;
  role: string;
  group: string;
  manage: boolean;
  admin: boolean;
}
export interface Task {
  has_draft?: boolean;
  draft_run?: boolean;
  sequence?: number;
  upload?: { extensions: string[]; max_size_bytes?: number };
  fields?: ReviewField[];
  form?: ReviewForm;
  tags?: string[];
  workflow: string;
  run: string;
  task_id: string;
  definition: string;
  prompt: string;
  evidence?: string;
  claimed_by?: string;
  claim_until?: string;
  expires_at?: string;
  due_at?: string;
  remind_at?: string;
  remind_who?: 'group' | 'claimant';
  escalated_from?: string;
}
interface QueueSummary {
  workflow: string;
  task: string;
  group: string;
  due_at?: string;
  escalated_from?: string;
  assigned: boolean;
}
type QueueView =
  | 'Board'
  | 'Available'
  | 'Mine'
  | 'Reminders'
  | 'Completed'
  | 'Unassigned'
  | 'Due soon'
  | 'Overdue';
export interface CompletedTask {
  draft_run?: boolean;
  workflow: string;
  run: string;
  task: string;
  definition: string;
  operation: string;
  actor: string;
  at: string;
  status: string;
  tags?: string[];
  changed_fields?: string[];
}
type RosterTab = 'members' | 'groups' | 'assign';
interface ReviewGroup {
  id: string;
  name: string;
}
interface Member {
  routing?: { available: boolean; capacity: number; skills?: string[] };
  additional_groups?: string[];
  email: string;
  role: string;
  group: string;
}
interface Change {
  email: string;
  action: string;
}

@Component({
  selector: 'rl-review',
  imports: [
    ReviewGroupTable,
    ReviewReport,
    ReviewBoard,
    NgTemplateOutlet,
    ReviewFields,
    ReviewHistory,
    DatePipe,
    ThemePicker,
    UiIcon,
  ],
  templateUrl: './review-desk.html',
  styleUrl: './review-desk.scss',
})
export class ReviewDesk implements OnInit {
  public readonly session = new ReviewSession();
  @ViewChild('drawer') private drawer?: ElementRef<HTMLDialogElement>;
  public readonly mobile = signal(window.innerWidth < 900);
  private readonly sidebarCollapsed = signal(false);
  public readonly compact = computed(() => !this.mobile() && this.sidebarCollapsed());
  public readonly railTooltip = signal<{
    label: string;
    top: number;
    fromFocus: boolean;
  } | null>(null);

  @HostListener('window:resize')
  public resizeSidebar() {
    this.railTooltip.set(null);
    this.mobile.set(window.innerWidth < 900);
  }

  public toggleSidebar() {
    const drawer = this.drawer?.nativeElement;
    if (drawer) {
      if (drawer.open) drawer.close();
      else drawer.showModal();
      return;
    }
    this.sidebarCollapsed.update((collapsed) => !collapsed);
  }

  public showRailTooltip(event: Event) {
    if (!this.compact()) return;
    const button = (event.target as Element).closest('button');
    if (!button || button.disabled || button.closest('dialog, [popover]')) {
      this.hidePointerTooltip();
      return;
    }
    const label = button.getAttribute('aria-label') || button.textContent.trim();
    const rect = button.getBoundingClientRect();
    this.railTooltip.set({
      label,
      top: Math.max(24, Math.min(window.innerHeight - 24, rect.top + rect.height / 2)),
      fromFocus: event.type === 'focusin',
    });
  }

  public hidePointerTooltip() {
    if (!this.railTooltip()?.fromFocus) this.railTooltip.set(null);
  }

  public readonly teams = signal<Team[]>([]);
  public readonly team = signal<Team | undefined>(undefined);
  public readonly tasks = signal<Task[]>([]);
  public readonly view = signal<QueueView>('Available');
  public readonly tabs = ['Available', 'Mine', 'Reminders', 'Completed'] as const;
  public readonly boardItems = computed<BoardItem[]>(() =>
    this.tasks().map((task) => ({
      task,
      lane: this.mine(task) ? 'Mine' : this.claimed(task) ? 'With others' : 'Available',
      reminded: this.reminded(task),
      overdue: !!task.due_at && Date.parse(task.due_at) <= Date.now(),
    })),
  );
  public readonly boardDragging = signal(false);
  public readonly quietRefresh = signal(false);
  private completedCheckedAt = 0;
  private moreLoaded = false;

  @ViewChild('taskDialog')
  public set taskDialog(dialog: ElementRef<HTMLDialogElement> | undefined) {
    dialog?.nativeElement.showModal();
  }

  public closeTask() {
    if (this.busy() || !this.leave()) return;
    this.closeTaskAfterLeave();
  }

  private closeTaskAfterLeave() {
    this.dirty.set(false);
    this.chosen.set(undefined);
    this.attachment.set(undefined);
    this.stagedFile = undefined;
    this.timelineOpen.set(false);
  }
  public readonly managerTabs = ['Unassigned', 'Due soon', 'Overdue'] as const;
  public readonly summaries = signal<QueueSummary[]>([]);

  public managerFilter() {
    switch (this.view()) {
      case 'Unassigned':
        return 'unassigned';
      case 'Due soon':
        return 'due-soon';
      case 'Overdue':
        return 'overdue';
      default:
        return '';
    }
  }

  public reminded(t: Task) {
    const now = Date.now();
    return (
      !!t.remind_at &&
      Date.parse(t.remind_at) <= now &&
      !!t.due_at &&
      now < Date.parse(t.due_at) &&
      (t.remind_who !== 'claimant' || !this.claimed(t) || this.mine(t))
    );
  }
  public readonly completed = signal<CompletedTask[]>([]);
  public readonly next = signal(0);
  public readonly timelineOpen = signal(false);
  public readonly submitted = signal(false);
  public readonly dirty = signal(false);
  public readonly actionLabels = reviewActionLabels;
  public readonly outcome: Record<string, string> = {
    approve: 'Approved',
    reject: 'Rejected',
    confirm: 'Confirmed',
    submit: 'Submitted',
    submit_file: 'File submitted',
  };

  @HostListener('window:beforeunload', ['$event'])
  public beforeUnload(event: BeforeUnloadEvent) {
    if (this.dirty()) event.preventDefault();
  }

  private leave() {
    return !this.dirty() || window.confirm('Leave without saving your review draft?');
  }

  public changeView(view: QueueView) {
    if (this.busy() || !this.leave()) return;
    this.dirty.set(false);
    this.chosen.set(undefined);
    this.summaries.set([]);
    this.history.set(false);
    this.initialRun.set(undefined);
    this.view.set(view);
    this.refresh();
  }

  public visibleTasks() {
    return this.tasks().filter((t) =>
      this.view() === 'Reminders'
        ? this.reminded(t)
        : this.view() === 'Mine'
          ? this.mine(t)
          : !this.claimed(t),
    );
  }

  public async loadCompleted(offset: number, keepOlder = false) {
    const page = await this.session.call<{
      tasks: CompletedTask[];
      next: number;
    }>(this.path('tasks?view=completed&offset=' + offset));
    // New runs can shift the offset while the reviewer pages through decisions.
    const preserve = keepOlder && this.moreLoaded && !!page.next;
    const rows = offset
      ? [...this.completed(), ...page.tasks]
      : preserve
        ? [...page.tasks, ...this.completed()]
        : page.tasks;
    this.completed.set([...new Map(rows.map((row) => [row.run + ':' + row.task, row])).values()]);
    this.completedCheckedAt = Date.now();
    this.moreLoaded = offset > 0 || preserve;
    if (!preserve) this.next.set(page.next);
  }
  public readonly groupOptions = signal<ReviewGroup[]>([]);
  public readonly rosterGroup = signal('');
  public readonly rosterTabs: RosterTab[] = ['members', 'groups', 'assign'];
  public readonly rosterTab = signal<RosterTab>('members');
  public readonly memberSearch = signal('');
  public readonly newEmail = signal('');
  public readonly managerCount = computed(
    () => this.members().filter((m) => m.role === 'review_manager').length,
  );
  public readonly available = signal(false);
  public readonly capacity = signal(5);
  public readonly skills = signal('');
  public readonly editing = signal<Member | undefined>(undefined);
  public readonly picked = signal<string[]>([]);
  public readonly retainedGroups = computed(() =>
    this.picked().filter((id) => !this.groupOptions().some((group) => group.id === id)),
  );
  public readonly removing = signal<Member | undefined>(undefined);
  public readonly visibleMembers = computed(() => {
    const term = this.memberSearch().trim().toLowerCase();
    const group = this.rosterGroup();
    return this.members().filter(
      (member) =>
        (!group || member.group === group || member.additional_groups?.includes(group)) &&
        member.email.toLowerCase().includes(term),
    );
  });
  public readonly groupRows = computed(() => {
    const rows = this.groupOptions().map((group) => ({ ...group, reviewers: 0, managers: 0 }));
    const byID = new Map(rows.map((row) => [row.id, row]));
    for (const member of this.members()) {
      for (const id of new Set([member.group, ...(member.additional_groups ?? [])])) {
        const row = byID.get(id);
        if (row) row[member.role === 'review_manager' ? 'managers' : 'reviewers']++;
      }
    }
    return rows;
  });

  public showGroupMembers(id: string) {
    this.memberSearch.set('');
    this.selectRosterGroup(id);
    this.selectRosterTab('members');
  }

  public selectRosterTab(tab: RosterTab) {
    if (this.busy() || tab === this.rosterTab()) return;
    this.notice.set('');
    this.error.set('');
    if (this.editing()) this.beginAssignment();
    this.rosterTab.set(tab);
  }

  public rosterTabKey(event: KeyboardEvent) {
    const buttons = Array.from(
      (event.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('[role="tab"]'),
    );
    const index = buttons.indexOf(event.target as HTMLButtonElement);
    if (index < 0) return;
    let next: number;
    switch (event.key) {
      case 'ArrowLeft':
        next = (index + buttons.length - 1) % buttons.length;
        break;
      case 'ArrowRight':
        next = (index + 1) % buttons.length;
        break;
      case 'Home':
        next = 0;
        break;
      case 'End':
        next = buttons.length - 1;
        break;
      default:
        return;
    }
    event.preventDefault();
    buttons[next].click();
    buttons[next].focus();
  }

  public cancelAssignment() {
    if (!this.editing()) this.newEmail.set('');
    this.beginAssignment();
    this.selectRosterTab('members');
  }

  public editReviewer(member: Member) {
    this.selectRosterTab('assign');
    this.beginAssignment(member);
  }

  public beginAssignment(member?: Member) {
    this.editing.set(member);
    this.available.set(member?.routing?.available ?? false);
    this.capacity.set(member?.routing?.capacity ?? 5);
    this.skills.set(member?.routing?.skills?.join(', ') ?? '');
    this.picked.set(
      member
        ? [member.group, ...(member.additional_groups ?? [])]
        : this.rosterGroup()
          ? [this.rosterGroup()]
          : [],
    );
  }

  public pickGroup(id: string) {
    this.picked.update((ids) =>
      ids.includes(id) ? ids.filter((value) => value !== id) : [...ids, id],
    );
  }

  public selectRosterGroup(id: string) {
    this.rosterGroup.set(id);
    this.beginAssignment();
  }
  public readonly members = signal<Member[]>([]);
  public readonly preview = signal<Change[]>([]);
  public readonly busy = signal(false);
  public readonly error = signal('');
  public readonly notice = signal('');
  public readonly history = signal(false);
  public readonly initialRun = signal<Pick<Task, 'workflow' | 'run'> | undefined>(undefined);
  public readonly attachment = signal<File | undefined>(undefined);
  public readonly entries = signal<Partial<Record<string, string | number | boolean>>>({});
  public readonly report = signal<'mine' | 'team' | undefined>(undefined);

  public showReport(scope: 'mine' | 'team') {
    if (scope === 'team' && this.team()?.role !== 'review_manager') return;
    if (this.busy() || !this.team()?.role || !this.leave()) return;
    this.drawer?.nativeElement.close();
    this.closeTaskAfterLeave();
    this.roster.set(false);
    this.history.set(false);
    this.notice.set('');
    this.error.set('');
    this.report.set(scope);
  }
  public readonly roster = signal(false);
  public readonly chosen = signal<Task | undefined>(undefined);
  public readonly fileName = signal('');
  public readonly dragging = signal(false);
  public readonly csv = signal('');
  public readonly reason = signal('');
  private stagedFile?: { file: File; run: string; task: string; lease: string };
  private readonly retries = new Map<string, string>();
  public readonly user = signal<{ name: string; email: string }>({
    name: '',
    email: '',
  });

  public get accountName() {
    return this.user().name || this.user().email || 'My account';
  }

  public get initials() {
    const parts = this.accountName.trim().split(/\s+/);
    return (
      parts[0].slice(0, 1) + (parts.length > 1 ? parts[parts.length - 1].slice(0, 1) : '')
    ).toUpperCase();
  }

  public roleLabel(team: Team) {
    if (team.role === 'review_manager') return 'Review manager';
    if (team.role === 'reviewer') return 'Reviewer';
    return team.admin ? 'Team admin' : 'Team member';
  }
  public subject = '';
  public signedIn = signal(false);
  private inboxTimer?: ReturnType<typeof setInterval>;

  public ngOnDestroy() {
    clearInterval(this.inboxTimer);
  }

  public async ngOnInit() {
    await this.perform(async () => {
      await this.session.signIn();
      await this.loadTeams();
      this.signedIn.set(true);
      const first = this.teams()[0];
      if (first) await this.switchTeam(first.id);
      clearInterval(this.inboxTimer);
      this.inboxTimer = setInterval(() => {
        if (
          !document.hidden &&
          !this.boardDragging() &&
          !this.report() &&
          this.team() &&
          !this.busy() &&
          !this.chosen() &&
          !this.roster() &&
          !this.history() &&
          this.view() !== 'Completed'
        )
          void this.perform(() => this.reloadInbox(), true);
      }, 3000);
    });
  }

  private async loadTeams() {
    const me = await this.session.call<{
      teams: Team[];
      subject: string;
      user?: { name: string; email: string };
    }>('me');
    this.subject = me.subject;
    if (me.user) this.user.set(me.user);
    this.teams.set(me.teams);
  }

  public async perform(action: () => Promise<void>, quiet = false) {
    if (this.busy()) return;
    if (!quiet) {
      this.error.set('');
      this.notice.set('');
    }
    this.quietRefresh.set(quiet);
    this.busy.set(true);
    try {
      await action();
    } catch (e) {
      this.error.set(e instanceof Error ? e.message : 'Request failed.');
    } finally {
      this.quietRefresh.set(false);
      this.busy.set(false);
    }
  }

  private path(suffix: string) {
    return 'teams/' + encodeURIComponent(this.team()!.id) + '/' + suffix;
  }

  public selectTeam(id: string) {
    if (!this.leave()) return;
    void this.perform(() => this.switchTeam(id));
  }

  public selectGroup(group: string) {
    const team = this.team();
    if (!team?.groups?.includes(group) || !this.leave()) return;
    void this.perform(() => this.switchTeam(team.id, group));
  }

  private async switchTeam(id: string, group?: string) {
    const team = this.teams().find((t) => t.id === id);
    if (!team) return;
    this.stagedFile = undefined;
    this.attachment.set(undefined);
    this.entries.set({});
    this.dirty.set(false);
    this.completed.set([]);
    this.moreLoaded = false;
    this.completedCheckedAt = 0;
    this.next.set(0);
    if (this.view() !== 'Board') this.view.set('Available');
    this.summaries.set([]);
    this.session.reviewGroup = group || team.group || '';
    this.team.set(team);
    if (!group || !team.role) this.report.set(undefined);
    this.history.set(false);
    this.initialRun.set(undefined);
    this.roster.set(false);
    this.chosen.set(undefined);
    this.reason.set('');
    this.clearUpload();
    this.tasks.set([]);
    this.members.set([]);
    this.groupOptions.set([]);
    this.rosterTab.set('members');
    this.memberSearch.set('');
    this.newEmail.set('');
    this.selectRosterGroup('');
    if (!this.report()) await this.load();
  }

  public showRoster(value: boolean) {
    if (this.busy() || !this.leave()) return;
    this.drawer?.nativeElement.close();
    this.report.set(undefined);
    this.dirty.set(false);
    this.chosen.set(undefined);
    void this.perform(async () => {
      this.history.set(false);
      this.initialRun.set(undefined);
      if (!value) {
        await this.reloadInbox();
        return;
      }
      this.rosterTab.set('members');
      this.roster.set(true);
      await this.load();
    });
  }

  public refresh() {
    void this.perform(() => (this.roster() ? this.load() : this.reloadInbox()));
  }

  private async reloadInbox() {
    const selected = this.team()?.id;
    await this.loadTeams();
    const team = this.teams().find((item) => item.id === selected) ?? this.teams()[0];
    if (
      team &&
      team.id === selected &&
      team.role === this.team()?.role &&
      team.group === this.team()?.group &&
      (!this.session.reviewGroup ||
        (team.groups ?? [team.group]).includes(this.session.reviewGroup))
    ) {
      this.team.set(team);
      this.roster.set(false);
      await this.load();
    } else if (team) {
      await this.switchTeam(team.id);
    } else {
      this.session.reviewGroup = '';
      this.team.set(undefined);
      this.tasks.set([]);
      this.chosen.set(undefined);
      this.members.set([]);
    }
  }

  private async load() {
    if (this.roster()) {
      const data = await this.session.call<{ members: Member[]; groups: ReviewGroup[] }>(
        this.path('members'),
      );
      this.members.set(data.members);
      this.groupOptions.set(data.groups);
      if (!data.groups.some((group) => group.id === this.rosterGroup())) this.rosterGroup.set('');
      this.beginAssignment();
      return;
    }
    if (!this.team()?.role) return;
    if (this.view() === 'Completed') {
      await this.loadCompleted(0);
      return;
    }
    const filter = this.managerFilter();
    if (filter && this.team()?.role === 'review_manager') {
      const rows: QueueSummary[] = [];
      let after = '';
      do {
        const page = await this.session.call<{ tasks: QueueSummary[]; next: string }>(
          this.path('tasks?view=' + filter + '&after=' + encodeURIComponent(after)),
        );
        rows.push(...page.tasks);
        after = page.next;
      } while (after);
      this.summaries.set(
        rows.sort(
          (a, b) =>
            (a.due_at ? Date.parse(a.due_at) : Infinity) -
            (b.due_at ? Date.parse(b.due_at) : Infinity),
        ),
      );
      return;
    }
    const tasks: Task[] = [];
    let next = '';
    do {
      const data = await this.session.call<{ tasks: Task[]; next: string }>(
        this.path('tasks?after=' + encodeURIComponent(next)),
      );
      tasks.push(...data.tasks);
      next = data.next;
    } while (next);
    const previous = this.tasks();
    this.tasks.set(tasks);
    if (this.view() === 'Board') {
      // Completed decisions use a separate run-history query. Refresh on a
      // disappearing task, explicit refresh, or periodically while idle.
      const open = new Set(tasks.map((task) => task.run + ':' + task.task_id));
      const removed = previous.some((task) => !open.has(task.run + ':' + task.task_id));
      if (!this.quietRefresh() || removed || Date.now() - this.completedCheckedAt >= 30_000) {
        await this.loadCompleted(0, this.quietRefresh());
      }
    }
    const selected = this.chosen();
    const fresh = tasks.find((t) => t.run === selected?.run && t.task_id === selected.task_id);
    this.chosen.set(fresh);
    if (!fresh || !this.mine(fresh) || fresh.claim_until !== selected?.claim_until) {
      this.entries.set({});
      this.reason.set('');
      this.dirty.set(false);
    }
  }

  public showHistory(task?: Pick<Task, 'workflow' | 'run'>) {
    if (!this.leave()) return;
    this.closeTaskAfterLeave();
    this.report.set(undefined);
    this.initialRun.set(task);
    this.roster.set(false);
    this.history.set(true);
  }

  public editAnswer() {
    this.dirty.set(true);
    this.error.set('');
  }

  public action(task: Task) {
    return reviewActions[task.form?.mode || 'approval'];
  }

  public needsFile(task: Task) {
    return (
      !!task.upload && reviewVisible(task.form?.upload_when, task.fields || [], this.entries())
    );
  }

  public needReason(task: Task, op: string) {
    return task.form ? !!task.form.reason_on?.includes(op) : true;
  }

  public complete(task: Task) {
    const answers = reviewValues(task.fields || [], this.entries());
    return (
      (!this.needsFile(task) || !!this.attachment()) &&
      (task.fields || []).every((f) => {
        if (f.optional || !reviewVisible(f.when, task.fields || [], this.entries())) return true;
        const v = answers[f.key];
        return (
          v !== undefined &&
          (typeof v !== 'string' || !!v.trim()) &&
          (typeof v !== 'number' || Number.isFinite(v))
        );
      })
    );
  }

  public pick(task: Task) {
    if (!this.leave()) return;
    void this.perform(async () => {
      this.selectTask(task);
      await this.restoreDraft(task);
    });
  }

  private async restoreDraft(task: Task) {
    if (!task.form || !this.mine(task)) return;
    const result = await this.session.call<{
      draft?: { values?: ReviewAnswers; reason?: string };
    }>(this.path('tasks'), 'POST', {
      workflow: task.workflow,
      run: task.run,
      task: task.task_id,
      operation: 'open-draft',
      request_id: crypto.randomUUID(),
      claim_until: task.claim_until,
    });
    if (result.draft) {
      this.entries.set(result.draft.values || {});
      this.reason.set(result.draft.reason || '');
    }
  }

  private selectTask(task: Task) {
    this.submitted.set(false);
    this.dirty.set(false);
    this.stagedFile = undefined;
    this.attachment.set(undefined);
    this.entries.set(
      Object.fromEntries(
        (task.fields || []).filter((f) => f.value !== undefined).map((f) => [f.key, f.value!]),
      ),
    );
    this.chosen.set(task);
    this.reason.set('');
  }

  public claimed(task: Task) {
    return !!task.claim_until && Date.parse(task.claim_until) > Date.now();
  }

  public mine(task: Task) {
    return this.claimed(task) && task.claimed_by === this.subject;
  }

  public act(task: Task, operation: string) {
    void this.perform(async () => {
      const reason = operation === 'claim' ? '' : this.reason().trim();
      const submit = operation === this.action(task);
      if (submit || operation === 'reject') {
        this.submitted.set(true);
        if (this.needReason(task, operation) && !reason)
          throw new Error('Enter a reason for this action.');
        if (submit && !this.complete(task))
          throw new Error('Complete the required fields and attachments.');
      }
      const values =
        submit || operation === 'save-draft'
          ? reviewValues(task.fields || [], this.entries())
          : undefined;
      let file_lease: string | undefined;
      if (submit && this.needsFile(task)) {
        const file = this.attachment();
        if (!file) throw new Error('Choose a file to continue.');
        const staged = this.stagedFile;
        if (
          staged &&
          staged.file === file &&
          staged.run === task.run &&
          staged.task === task.task_id &&
          staged.lease === task.claim_until
        ) {
          file_lease = staged.lease;
        } else {
          const params = new URLSearchParams({
            workflow: task.workflow,
            run: task.run,
            task: task.task_id,
          });
          const uploaded = await this.session.call<{ lease: string }>(
            this.path('files?' + params),
            'PUT',
            file,
          );
          file_lease = uploaded.lease;
          this.stagedFile = {
            file,
            run: task.run,
            task: task.task_id,
            lease: file_lease,
          };
        }
      }
      const key = JSON.stringify([
        file_lease,
        task.claim_until,
        task.run,
        task.task_id,
        operation,
        reason,
        values,
      ]);
      const request_id = this.retries.get(key) ?? crypto.randomUUID();
      this.retries.set(key, request_id);
      const result = await this.session.call<{ claim_until: string }>(this.path('tasks'), 'POST', {
        workflow: task.workflow,
        run: task.run,
        task: task.task_id,
        operation,
        reason,
        request_id,
        claim_until: task.form && operation !== 'claim' ? task.claim_until : undefined,
        values,
        file_lease,
      });
      this.retries.delete(key);
      if (operation === 'claim') {
        const claimed = {
          ...task,
          claimed_by: this.subject,
          claim_until: result.claim_until,
        };
        this.tasks.update((list) =>
          list.map((item) =>
            item.run === task.run && item.task_id === task.task_id ? claimed : item,
          ),
        );
        if (!this.history() && this.view() !== 'Board') this.view.set('Mine');
        this.selectTask(claimed);
        await this.restoreDraft(claimed);
        this.notice.set('Claimed for 15 minutes.');
      } else if (operation === 'save-draft') {
        const saved = { ...task, has_draft: true };
        this.chosen.set(saved);
        this.tasks.update((rows) =>
          rows.map((row) => (row.run === task.run && row.task_id === task.task_id ? saved : row)),
        );
        this.dirty.set(false);
        this.notice.set('Draft saved. Attachments must be selected again when you reopen it.');
      } else {
        this.dirty.set(false);
        this.chosen.set(undefined);
        this.tasks.update((list) =>
          list.filter((t) => t.run !== task.run || t.task_id !== task.task_id),
        );
        this.notice.set('Decision recorded.');
        if (this.history()) return;
        if (this.view() === 'Board') await this.loadCompleted(0, true);
        else if (task.form) this.showHistory(task);
      }
    });
  }

  private clearUpload() {
    this.fileName.set('');
    this.csv.set('');
    this.preview.set([]);
    this.dragging.set(false);
  }

  public dragOver(event: DragEvent) {
    event.preventDefault();
    const transfer = event.dataTransfer;
    if (!transfer) return;
    const allowed = !this.busy() && transfer.types.includes('Files');
    transfer.dropEffect = allowed ? 'copy' : 'none';
    this.dragging.set(allowed);
  }

  public dropFile(event: DragEvent) {
    event.preventDefault();
    this.dragging.set(false);
    void this.upload(event.dataTransfer?.files);
  }

  public async upload(files: FileList | null | undefined) {
    if (!files?.length) return;
    const count = files.length;
    const file = files[0];
    await this.perform(async () => {
      this.clearUpload();
      if (count !== 1) throw new Error('Choose one CSV file at a time.');
      if (!/\.csv$/i.test(file.name)) throw new Error('Choose a file with a .csv extension.');
      if (file.size > 262144) throw new Error('Choose a CSV of 256 KiB or less.');
      const csv = await file.text();
      if (!csv.trim()) throw new Error('The CSV file is empty.');
      this.csv.set(csv);
      this.fileName.set(file.name);
    });
  }

  private async reloadRoster(preferredGroup?: string) {
    const id = this.team()?.id;
    await this.loadTeams();
    const team = this.teams().find((t) => t.id === id);
    if (!team) {
      this.team.set(undefined);
      this.members.set([]);
      this.session.reviewGroup = '';
      return;
    }
    const groups = team.groups ?? [team.group];
    if (preferredGroup && groups.includes(preferredGroup))
      this.session.reviewGroup = preferredGroup;
    else if (!groups.includes(this.session.reviewGroup))
      this.session.reviewGroup = team.group || '';
    this.team.set(team);
    await this.load();
  }

  public importMembers(apply: boolean) {
    void this.perform(async () => {
      const data = await this.session.call<{ changes: Change[] }>(
        this.path('members/' + (apply ? 'import' : 'preview')),
        'POST',
        { csv: this.csv() },
      );
      if (apply) {
        this.clearUpload();
        this.memberSearch.set('');
        this.rosterGroup.set('');
        this.rosterTab.set('members');
        await this.reloadRoster();
        this.notice.set('Review membership updated.');
      } else this.preview.set(data.changes);
    });
  }

  public saveReviewer(email: string) {
    const edit = this.editing();
    const [group, ...additional_groups] = this.picked();
    if (!group || !email.trim()) return;
    void this.perform(async () => {
      const result = await this.session.call<{ changes: Change[] }>(
        this.path(edit ? 'members/update' : 'members/add'),
        'POST',
        {
          email: email.trim(),
          role: 'reviewer',
          group,
          additional_groups,
          routing: {
            available: this.available(),
            capacity: this.capacity(),
            skills: this.skills()
              .split(',')
              .map((s) => s.trim())
              .filter(Boolean),
          },
        },
      );
      this.preview.set([]);
      if (!edit) this.newEmail.set('');
      this.memberSearch.set('');
      this.rosterTab.set('members');
      if (!this.picked().includes(this.rosterGroup())) this.rosterGroup.set('');
      await this.reloadRoster();
      this.notice.set(
        result.changes[0]?.action === 'unchanged'
          ? 'This person is already a review team member.'
          : edit
            ? 'Reviewer assignments updated.'
            : 'Reviewer added.',
      );
    });
  }

  public remove(member: Member) {
    void this.perform(async () => {
      await this.session.call(this.path('members/' + encodeURIComponent(member.email)), 'DELETE');
      this.preview.set([]);
      await this.reloadRoster();
    });
  }
}

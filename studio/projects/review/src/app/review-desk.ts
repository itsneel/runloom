import { Component, OnInit, signal } from "@angular/core";
import { ThemePicker, UiIcon } from "@runloom/studio-platform";
import { DatePipe } from "@angular/common";
import { ReviewHistory } from "./review-history";
import { ReviewSession } from "./review-session";

interface Team {
  id: string;
  name: string;
  role: string;
  group: string;
  manage: boolean;
  admin: boolean;
}
export interface Task {
  sequence?: number;
  upload?: { extensions: string[]; max_size_bytes?: number };
  fields?: {
    key: string;
    label: string;
    type: "text" | "number" | "boolean";
    value?: string | number | boolean;
  }[];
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
}
interface Member {
  email: string;
  role: string;
  group: string;
}
interface Change {
  email: string;
  action: string;
}

@Component({
  selector: "rl-review",
  imports: [ReviewHistory, DatePipe, ThemePicker, UiIcon],
  templateUrl: "./review-desk.html",
  styleUrl: "./review-desk.scss",
})
export class ReviewDesk implements OnInit {
  readonly session = new ReviewSession();
  readonly teams = signal<Team[]>([]);
  readonly team = signal<Team | undefined>(undefined);
  readonly tasks = signal<Task[]>([]);
  readonly members = signal<Member[]>([]);
  readonly preview = signal<Change[]>([]);
  readonly busy = signal(false);
  readonly error = signal("");
  readonly notice = signal("");
  readonly history = signal(false);
  readonly initialRun = signal<Task | undefined>(undefined);
  readonly attachment = signal<File | undefined>(undefined);
  readonly entries = signal<Partial<Record<string, string | number | boolean>>>(
    {},
  );
  readonly roster = signal(false);
  readonly chosen = signal<Task | undefined>(undefined);
  readonly fileName = signal("");
  readonly dragging = signal(false);
  readonly csv = signal("");
  readonly reason = signal("");
  private stagedFile?: { file: File; run: string; task: string; lease: string };
  private readonly retries = new Map<string, string>();
  readonly user = signal<{ name: string; email: string }>({
    name: "",
    email: "",
  });
  get accountName() {
    return this.user().name || this.user().email || "My account";
  }
  get initials() {
    const parts = this.accountName.trim().split(/\s+/);
    return (
      parts[0].slice(0, 1) +
      (parts.length > 1 ? parts[parts.length - 1].slice(0, 1) : "")
    ).toUpperCase();
  }
  roleLabel(team: Team) {
    if (team.role === "review_manager") return "Review manager";
    if (team.role === "reviewer") return "Reviewer";
    return team.admin ? "Team admin" : "Team member";
  }
  subject = "";
  signedIn = signal(false);
  async ngOnInit() {
    await this.perform(async () => {
      await this.session.signIn();
      await this.loadTeams();
      this.signedIn.set(true);
      const first = this.teams()[0];
      if (first) await this.switchTeam(first.id);
    });
  }
  private async loadTeams() {
    const me = await this.session.call<{
      teams: Team[];
      subject: string;
      user?: { name: string; email: string };
    }>("me");
    this.subject = me.subject;
    if (me.user) this.user.set(me.user);
    this.teams.set(me.teams);
  }
  async perform(action: () => Promise<void>) {
    if (this.busy()) return;
    this.error.set("");
    this.notice.set("");
    this.busy.set(true);
    try {
      await action();
    } catch (e) {
      this.error.set(e instanceof Error ? e.message : "Request failed.");
    } finally {
      this.busy.set(false);
    }
  }
  private path(suffix: string) {
    return "teams/" + encodeURIComponent(this.team()!.id) + "/" + suffix;
  }
  selectTeam(id: string) {
    void this.perform(() => this.switchTeam(id));
  }
  private async switchTeam(id: string) {
    const team = this.teams().find((t) => t.id === id);
    if (!team) return;
    this.stagedFile = undefined;
    this.attachment.set(undefined);
    this.entries.set({});
    this.team.set(team);
    this.history.set(false);
    this.initialRun.set(undefined);
    this.roster.set(false);
    this.chosen.set(undefined);
    this.reason.set("");
    this.clearUpload();
    this.tasks.set([]);
    this.members.set([]);
    await this.load();
  }
  showRoster(value: boolean) {
    void this.perform(async () => {
      this.history.set(false);
      this.initialRun.set(undefined);
      if (!value) {
        await this.reloadInbox();
        return;
      }
      this.roster.set(true);
      await this.load();
    });
  }
  refresh() {
    void this.perform(() => (this.roster() ? this.load() : this.reloadInbox()));
  }
  private async reloadInbox() {
    const selected = this.team()?.id;
    await this.loadTeams();
    const team =
      this.teams().find((item) => item.id === selected) ?? this.teams()[0];
    if (
      team &&
      team.id === selected &&
      team.role === this.team()?.role &&
      team.group === this.team()?.group
    ) {
      this.team.set(team);
      this.roster.set(false);
      await this.load();
    } else if (team) {
      await this.switchTeam(team.id);
    } else {
      this.team.set(undefined);
      this.tasks.set([]);
      this.chosen.set(undefined);
      this.members.set([]);
    }
  }
  private async load() {
    if (this.roster()) {
      const data = await this.session.call<{ members: Member[] }>(
        this.path("members"),
      );
      this.members.set(data.members);
      return;
    }
    if (!this.team()?.role) return;
    const tasks: Task[] = [];
    let next = "";
    do {
      const data = await this.session.call<{ tasks: Task[]; next: string }>(
        this.path("tasks?after=" + encodeURIComponent(next)),
      );
      tasks.push(...data.tasks);
      next = data.next;
    } while (next);
    this.tasks.set(tasks);
    const selected = this.chosen();
    this.chosen.set(
      tasks.find(
        (t) => t.run === selected?.run && t.task_id === selected.task_id,
      ),
    );
  }
  showHistory(task?: Task) {
    this.initialRun.set(task);
    this.roster.set(false);
    this.history.set(true);
  }
  openTask(task: Task) {
    this.history.set(false);
    this.roster.set(false);
    this.pick(task);
  }
  editField(key: string, value: string, type: string) {
    this.entries.update((entries) => {
      const next = { ...entries };
      if (value === "") {
        delete next[key];
      } else {
        next[key] =
          type === "number"
            ? Number(value)
            : type === "boolean"
              ? value === "true"
              : value;
      }
      return next;
    });
  }
  complete(task: Task) {
    return (
      (!task.upload || !!this.attachment()) &&
      (task.fields || []).every((f) => {
        const v = this.entries()[f.key];
        return (
          v !== undefined &&
          (typeof v !== "string" || v.trim() !== "") &&
          (typeof v !== "number" || Number.isFinite(v))
        );
      })
    );
  }
  pick(task: Task) {
    this.stagedFile = undefined;
    this.attachment.set(undefined);
    this.entries.set(
      Object.fromEntries(
        (task.fields || [])
          .filter((f) => f.value !== undefined)
          .map((f) => [f.key, f.value!]),
      ),
    );
    this.chosen.set(task);
    this.reason.set("");
  }
  claimed(task: Task) {
    return !!task.claim_until && Date.parse(task.claim_until) > Date.now();
  }
  mine(task: Task) {
    return this.claimed(task) && task.claimed_by === this.subject;
  }
  act(task: Task, operation: string) {
    void this.perform(async () => {
      const reason = operation === "claim" ? "" : this.reason().trim();
      const values = operation === "approve" ? this.entries() : undefined;
      let file_lease: string | undefined;
      if (operation === "approve" && task.upload) {
        const file = this.attachment();
        if (!file) throw new Error("Choose a file to continue.");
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
            this.path("files?" + params),
            "PUT",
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
        task.run,
        task.task_id,
        operation,
        reason,
        values,
      ]);
      const request_id = this.retries.get(key) ?? crypto.randomUUID();
      this.retries.set(key, request_id);
      const result = await this.session.call<{ claim_until: string }>(
        this.path("tasks"),
        "POST",
        {
          workflow: task.workflow,
          run: task.run,
          task: task.task_id,
          operation,
          reason,
          request_id,
          values,
          file_lease,
        },
      );
      this.retries.delete(key);
      if (operation === "claim") {
        const claimed = {
          ...task,
          claimed_by: this.subject,
          claim_until: result.claim_until,
        };
        this.tasks.update((list) =>
          list.map((item) =>
            item.run === task.run && item.task_id === task.task_id
              ? claimed
              : item,
          ),
        );
        this.chosen.set(claimed);
        this.notice.set("Claimed for 15 minutes.");
      } else {
        this.chosen.set(undefined);
        this.tasks.update((list) =>
          list.filter((t) => t.run !== task.run || t.task_id !== task.task_id),
        );
        this.notice.set("Decision recorded.");
      }
    });
  }
  private clearUpload() {
    this.fileName.set("");
    this.csv.set("");
    this.preview.set([]);
    this.dragging.set(false);
  }
  dragOver(event: DragEvent) {
    event.preventDefault();
    const transfer = event.dataTransfer;
    if (!transfer) return;
    const allowed = !this.busy() && transfer.types.includes("Files");
    transfer.dropEffect = allowed ? "copy" : "none";
    this.dragging.set(allowed);
  }
  dropFile(event: DragEvent) {
    event.preventDefault();
    this.dragging.set(false);
    void this.upload(event.dataTransfer?.files);
  }
  async upload(files: FileList | null | undefined) {
    if (!files?.length) return;
    const count = files.length;
    const file = files[0];
    await this.perform(async () => {
      this.clearUpload();
      if (count !== 1) throw new Error("Choose one CSV file at a time.");
      if (!/\.csv$/i.test(file.name))
        throw new Error("Choose a file with a .csv extension.");
      if (file.size > 262144)
        throw new Error("Choose a CSV of 256 KiB or less.");
      const csv = await file.text();
      if (!csv.trim()) throw new Error("The CSV file is empty.");
      this.csv.set(csv);
      this.fileName.set(file.name);
    });
  }
  importMembers(apply: boolean) {
    void this.perform(async () => {
      const data = await this.session.call<{ changes: Change[] }>(
        this.path("members/" + (apply ? "import" : "preview")),
        "POST",
        { csv: this.csv() },
      );
      if (apply) {
        this.clearUpload();
        await this.load();
        this.notice.set("Review membership updated.");
      } else this.preview.set(data.changes);
    });
  }
  addMember(form: HTMLFormElement, email: string, role: string, group: string) {
    void this.perform(async () => {
      const result = await this.session.call<{ changes: Change[] }>(
        this.path("members/add"),
        "POST",
        { email: email.trim(), role, group: group.trim() },
      );
      // A change to the roster invalidates any earlier bulk preview.
      this.preview.set([]);
      form.reset();
      await this.load();
      this.notice.set(
        result.changes[0]?.action === "unchanged"
          ? "This person is already a review team member."
          : "Review team member added.",
      );
    });
  }
  remove(member: Member) {
    if (!confirm("Remove " + member.email + " from this review team?")) return;
    void this.perform(async () => {
      await this.session.call(
        this.path("members/" + encodeURIComponent(member.email)),
        "DELETE",
      );
      await this.load();
    });
  }
}

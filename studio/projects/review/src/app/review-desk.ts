import { Component, OnInit, signal } from "@angular/core";
import { ThemePicker, UiIcon } from "@runloom/studio-platform";
import { DatePipe } from "@angular/common";
import { ReviewSession } from "./review-session";

interface Team {
  id: string;
  name: string;
  role: string;
  group: string;
  manage: boolean;
  admin: boolean;
}
interface Task {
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
  imports: [DatePipe, ThemePicker, UiIcon],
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
  readonly roster = signal(false);
  readonly chosen = signal<Task | undefined>(undefined);
  readonly fileName = signal("");
  readonly dragging = signal(false);
  readonly csv = signal("");
  readonly reason = signal("");
  private readonly retries = new Map<string, string>();
  subject = "";
  signedIn = signal(false);
  async ngOnInit() {
    await this.perform(async () => {
      await this.session.signIn();
      const me = await this.session.call<{ teams: Team[]; subject: string }>(
        "me",
      );
      this.subject = me.subject;
      this.signedIn.set(true);
      this.teams.set(me.teams);
      if (me.teams.length) await this.switchTeam(me.teams[0].id);
    });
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
    this.team.set(team);
    this.roster.set(!team.role);
    this.chosen.set(undefined);
    this.reason.set("");
    this.clearUpload();
    this.tasks.set([]);
    this.members.set([]);
    await this.load();
  }
  showRoster(value: boolean) {
    void this.perform(async () => {
      this.roster.set(value);
      await this.load();
    });
  }
  refresh() {
    void this.perform(() => this.load());
  }
  private async load() {
    if (this.roster()) {
      const data = await this.session.call<{ members: Member[] }>(
        this.path("members"),
      );
      this.members.set(data.members);
      return;
    }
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
  pick(task: Task) {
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
      const key = JSON.stringify([task.run, task.task_id, operation, reason]);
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

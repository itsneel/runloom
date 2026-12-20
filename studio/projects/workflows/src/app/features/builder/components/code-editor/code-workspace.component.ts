import {
  Component,
  ViewChild,
  ElementRef,
  ChangeDetectorRef,
  Input,
  Output,
  EventEmitter,
  inject,
  AfterViewInit,
  OnChanges,
  OnDestroy,
  HostListener,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { UiIcon } from '@runloom/studio-platform';
import { openSearchPanel, closeSearchPanel } from '@codemirror/search';
import { closeCompletion } from '@codemirror/autocomplete';
import { undo, redo } from '@codemirror/commands';
import { diagnosticCount, nextDiagnostic } from '@codemirror/lint';
import type { WorkflowStep, WorkflowRunRecord } from '../../../../core/models/workflow.types';
import { WorkflowApiService } from '../../../../core/api/workflow-api.service';
import { CodeAssistant } from '../../services/code-assistant';
import { CodePane } from './code-panes';
import {
  beautify,
  inputFields,
  objectInput,
  outputSamples,
  codePrompt,
  suggestedSource,
  type CodeTask,
} from '../../model/code-tools';

@Component({
  selector: 'runloom-code-workspace',
  imports: [FormsModule, UiIcon],
  providers: [CodeAssistant],
  templateUrl: './code-workspace.component.html',
  styleUrl: './code-workspace.component.scss',
})
export class CodeWorkspace implements AfterViewInit, OnChanges, OnDestroy {
  @Input({ required: true }) public step!: WorkflowStep;
  @Input({ required: true }) public definitionId!: string;
  @Input({ required: true }) public editable = false;
  @Input({ required: true }) public initialSample = '';
  @Input({ required: true }) public saveDraft!: (
    step: WorkflowStep,
    source: string,
  ) => Promise<void>;
  @Output() public dismiss = new EventEmitter<void>();
  @ViewChild('dialog') private dialog!: ElementRef<HTMLDialogElement>;
  @ViewChild('aux') private aux!: ElementRef<HTMLDialogElement>;
  @ViewChild('source') private source!: ElementRef<HTMLElement>;
  @ViewChild('input') private input!: ElementRef<HTMLElement>;
  @ViewChild('output') private output!: ElementRef<HTMLElement>;
  private readonly api = inject(WorkflowApiService);
  private readonly lumi = inject(CodeAssistant);
  private readonly cd = inject(ChangeDetectorRef);
  private initialCode = '';
  private code!: CodePane;
  private data!: CodePane;
  private result!: CodePane;
  private revision = 0;
  private request = 0;
  private active = true;
  private abort?: AbortController;
  public sample = '';
  public value = '';
  public position = 'Ln 1, Col 1';
  public status = '';
  public outcome = '';
  public failed = false;
  public errorLine = 0;
  public testing = false;
  public saving = false;
  public formatting = false;
  public wide = false;
  public split = 60;
  public rows = 50;
  public panel: 'Close editor' | 'Load previous output' | 'Ask Lumi' = 'Close editor';
  public modalError = '';
  public loading = false;
  public runs: WorkflowRunRecord[] = [];
  public run = '';
  public options: ReturnType<typeof outputSamples> = [];
  public choice = 0;
  public origin = '';
  private usedHistory = false;
  public task: CodeTask = 'Explain';
  public instruction = '';
  public answer = '';
  public suggestion?: string;
  private requestedRevision = 0;
  public readonly key = /Mac|iPad|iPhone/.test(navigator.platform) ? '⌘' : 'Ctrl';

  public get writable() {
    return this.editable && !this.saving;
  }

  public get dirty() {
    return this.value !== this.initialCode || this.sample !== this.initialSample;
  }

  public get issues() {
    return this.code ? diagnosticCount(this.code.view.state) : 0;
  }

  public ngAfterViewInit() {
    this.value = this.initialCode = this.step.code?.source ?? '';
    this.sample = this.initialSample;
    this.dialog.nativeElement.showModal();
    this.code = new CodePane(
      this.source.nativeElement,
      'JavaScript source',
      this.value,
      this.editable,
      (value) => {
        this.value = value;
        this.changed();
      },
      (path) => inputFields(this.step.with, this.sample, path),
      (text) => {
        this.position = text;
        this.cd.markForCheck();
      },
    );
    this.data = new CodePane(
      this.input.nativeElement,
      'Sample input JSON',
      this.sample,
      this.editable,
      (text) => {
        this.sample = text;
        this.origin = '';
        this.changed();
      },
    );
    this.result = new CodePane(this.output.nativeElement, 'Test output', '', false, () => {});
    this.code.view.focus();
    this.cd.detectChanges();
  }

  public ngOnChanges() {
    if (this.code) {
      this.lockEditors();
      if (!this.editable) {
        this.closePanel();
        if (this.usedHistory) {
          this.data.replace(this.initialSample, false);
          this.origin = '';
        }
        this.changed();
        this.status = 'Read-only. Copy your changes before closing.';
      }
    }
  }

  private lockEditors() {
    this.code.setEditable(this.writable);
    this.data.setEditable(this.writable);
  }

  public ngOnDestroy() {
    this.active = false;
    this.abort?.abort();
    this.code?.destroy();
    this.data?.destroy();
    this.result?.destroy();
    this.dialog?.nativeElement.close();
  }

  private changed() {
    this.revision++;
    this.status = this.outcome = '';
    this.errorLine = 0;
    this.failed = false;
    this.result?.replace('', false);
    this.cd.markForCheck();
  }

  @HostListener('window:beforeunload', ['$event'])
  public beforeUnload(event: BeforeUnloadEvent) {
    if (this.dirty) event.preventDefault();
  }

  public shortcut(event: KeyboardEvent) {
    event.stopPropagation();
    if (event.isComposing || this.aux.nativeElement.open) return;
    // The Studio shell cancels browser Save during capture, before this dialog receives it.
    if (
      event.defaultPrevented &&
      !((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's')
    )
      return;
    const key = event.key.toLowerCase();
    if (key === 'escape') {
      event.preventDefault();
      for (const pane of [this.code, this.data, this.result]) {
        if (closeCompletion(pane.view) || closeSearchPanel(pane.view)) return;
      }
      this.close();
    } else if ((event.metaKey || event.ctrlKey) && key === 's') {
      event.preventDefault();
      void this.save();
    } else if ((event.metaKey || event.ctrlKey) && key === 'enter') {
      event.preventDefault();
      void this.test();
    } else if (event.altKey && event.shiftKey && event.code === 'KeyF') {
      event.preventDefault();
      void this.format();
    }
  }

  public close() {
    if (this.saving || this.aux.nativeElement.open) return;
    if (this.dirty) {
      this.openPanel('Close editor');
      return;
    }
    this.discard();
  }

  public discard() {
    this.closePanel();
    this.dialog.nativeElement.close();
    this.dismiss.emit();
  }

  public async save() {
    if (!this.writable || this.formatting) return;
    this.closePanel();
    this.saving = true;
    this.lockEditors();
    try {
      await this.saveDraft(this.step, this.value);
    } catch (e) {
      this.status = e instanceof Error ? e.message : 'Draft save failed. Try again.';
    } finally {
      if (this.active) {
        this.saving = false;
        this.lockEditors();
        this.cd.markForCheck();
      }
    }
  }

  public command(action: 'find' | 'undo' | 'redo' | 'issue') {
    this.code.view.focus();
    if (action === 'find') openSearchPanel(this.code.view);
    else if (action === 'issue') nextDiagnostic(this.code.view);
    else if (this.writable) (action === 'undo' ? undo : redo)(this.code.view);
  }

  public async format() {
    if (!this.writable || this.formatting) return;
    const revision = this.revision;
    this.formatting = true;
    try {
      const text = await beautify(this.value);
      if (this.active && this.writable && this.revision === revision) this.code.replace(text);
    } catch (e) {
      if (this.revision === revision)
        this.status = e instanceof Error ? e.message : 'Cannot format this JavaScript.';
    } finally {
      this.formatting = false;
      this.cd.markForCheck();
    }
  }

  public formatInput() {
    if (!this.writable) return;
    try {
      this.data.replace(JSON.stringify(objectInput(this.sample), null, 2));
    } catch (e) {
      this.status = e instanceof Error ? e.message : 'Invalid sample input.';
    }
  }

  public async copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      this.status = 'Copied.';
    } catch {
      this.status = 'Select the text and copy manually.';
    }
    this.cd.markForCheck();
  }

  public copyResult() {
    void this.copy(this.result.view.state.doc.toString());
  }

  public async test() {
    if (!this.writable || this.testing || !this.step.code) return;
    this.changed();
    const revision = this.revision,
      started = performance.now();
    this.testing = true;
    try {
      const response = await this.api.testCode(
        { ...this.step.code, source: this.value },
        objectInput(this.sample),
      );
      if (!this.active || revision !== this.revision) return;
      this.result.replace(JSON.stringify(response.output, null, 2) ?? 'null', false);
      this.outcome = 'Passed · ' + Math.round(performance.now() - started) + ' ms';
    } catch (e) {
      if (!this.active || revision !== this.revision) return;
      this.failed = true;
      this.outcome = 'Failed · ' + Math.round(performance.now() - started) + ' ms';
      const message =
        (e as { error?: { detail?: string } }).error?.detail ||
        (e instanceof Error ? e.message : 'Test failed. Try again.');
      this.errorLine = Number(/\bline\s+(\d+)/i.exec(message)?.[1] ?? 0);
      this.result.replace(
        (e as { status?: number }).status === 0
          ? 'The sandbox timed out or the connection was interrupted. Retry the test.'
          : message,
        false,
      );
    } finally {
      this.testing = false;
      this.cd.markForCheck();
    }
  }

  public jump() {
    const line = this.code.view.state.doc.line(
      Math.min(this.errorLine, this.code.view.state.doc.lines),
    );
    this.code.view.dispatch({ selection: { anchor: line.from }, scrollIntoView: true });
    this.code.view.focus();
  }

  public resize(event: PointerEvent, horizontal: boolean) {
    const handle = event.currentTarget as HTMLElement;
    const bounds = handle.parentElement!.getBoundingClientRect();
    handle.setPointerCapture(event.pointerId);
    handle.onpointermove = (move) => {
      if (!handle.hasPointerCapture(move.pointerId)) return;
      this.setSize(
        horizontal,
        horizontal
          ? (100 * (move.clientX - bounds.left)) / bounds.width
          : (100 * (move.clientY - bounds.top)) / bounds.height,
      );
      this.cd.markForCheck();
    };
    handle.onlostpointercapture = () => {
      handle.onpointermove = null;
    };
  }

  public resizeKey(event: KeyboardEvent, horizontal: boolean) {
    const keys = horizontal ? ['ArrowLeft', 'ArrowRight'] : ['ArrowUp', 'ArrowDown'];
    if (!keys.includes(event.key)) return;
    event.preventDefault();
    this.setSize(
      horizontal,
      (horizontal ? this.split : this.rows) + (event.key === keys[0] ? -5 : 5),
    );
  }

  private setSize(horizontal: boolean, value: number) {
    if (horizontal) this.split = Math.max(32, Math.min(72, value));
    else this.rows = Math.max(25, Math.min(75, value));
  }

  public openPanel(panel: typeof this.panel) {
    this.panel = panel;
    this.modalError = '';
    this.aux.nativeElement.showModal();
  }

  public closePanel() {
    this.request++;
    this.abort?.abort();
    this.loading = false;
    this.options = [];
    this.runs = [];
    this.run = '';
    this.answer = this.instruction = '';
    this.suggestion = undefined;
    this.aux.nativeElement.close();
  }

  public async history() {
    this.openPanel('Load previous output');
    const token = ++this.request;
    this.loading = true;
    try {
      const runs = await this.api.recentCodeSamples(this.definitionId);
      if (token === this.request)
        this.runs = runs.filter((r) => r.definition_id === this.definitionId);
    } catch {
      if (token === this.request)
        this.modalError = 'Cannot load recent runs. Check access and retry.';
    } finally {
      if (token === this.request) this.loading = false;
      this.cd.markForCheck();
    }
  }

  public async inspect(run: string) {
    const token = ++this.request;
    this.run = run;
    this.options = [];
    this.choice = 0;
    this.modalError = '';
    this.loading = !!run;
    if (!run) return;
    try {
      const history = await this.api.runHistory(run);
      if (token === this.request) this.options = outputSamples(history, this.definitionId, run);
    } catch {
      if (token === this.request) this.modalError = 'This run is unavailable. Choose another run.';
    } finally {
      if (token === this.request) this.loading = false;
      this.cd.markForCheck();
    }
  }

  public loadSample() {
    const item = this.options[this.choice];
    if (!item || !this.writable) return;
    this.usedHistory = true;
    this.data.replace(item.text);
    this.origin = item.label + ' · ' + this.run;
    this.closePanel();
  }

  public async ask() {
    if (!this.writable || this.loading) return;
    const controller = (this.abort = new AbortController());
    this.loading = true;
    this.requestedRevision = this.revision;
    this.modalError = this.answer = '';
    this.suggestion = undefined;
    try {
      const prompt = codePrompt(
        this.task,
        this.instruction,
        this.value,
        inputFields(this.step.with, this.sample, []),
      );
      const answer = await this.lumi.ask(prompt, controller.signal);
      if (controller.signal.aborted) return;
      this.answer = answer;
      if (this.task !== 'Explain') this.suggestion = suggestedSource(answer);
    } catch (e) {
      if (!controller.signal.aborted)
        this.modalError =
          e instanceof Error && e.name === 'Error'
            ? e.message
            : 'Lumi unavailable. Continue editing or retry.';
    } finally {
      if (!controller.signal.aborted) {
        this.loading = false;
        this.cd.markForCheck();
      }
    }
  }

  public apply() {
    if (!this.writable || !this.suggestion || this.requestedRevision !== this.revision) return;
    this.code.replace(this.suggestion);
    this.closePanel();
    this.code.view.focus();
  }
}

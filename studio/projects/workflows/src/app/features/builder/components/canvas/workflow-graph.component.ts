import type { DebugSession } from '../../state/debug-session';
import { CommonModule } from '@angular/common';
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  ChangeDetectorRef,
  Component,
  DoCheck,
  ElementRef,
  EventEmitter,
  HostListener,
  Input,
  OnDestroy,
  Output,
  ViewChild,
  inject,
  effect,
} from '@angular/core';
import { Router } from '@angular/router';
import { UiIcon, WorkflowNodeIcon, workflowNodeAccent } from '@runloom/studio-platform';
import { WorkflowApiService } from '../../../../core/api/workflow-api.service';
import { AnnotationEditor, annotationColors } from './annotation-editor.component';
import { NoteMarkdown } from './note-markdown';
import { attributionLines } from './node-attribution';
import type {
  CanvasLayout,
  CanvasNote,
  CanvasSection,
  NodeAttribution,
  WorkflowStep,
  WorkflowSignalHandler,
} from '../../../../core/models/workflow.types';
import type { StepLocation } from '../../model/workflow-tree';
import {
  buildCanvas,
  projectCanvas,
  layoutPositions,
  droppedInSection,
  edgeGeometry,
  NODE_HEIGHT,
  NODE_WIDTH,
  zoomAt,
} from './canvas-layout';
import type { CanvasEdge, CanvasNode, CanvasScene, Point, SectionBox } from './canvas-layout';

@Component({
  selector: 'runloom-workflow-graph',
  changeDetection: ChangeDetectionStrategy.Default,
  imports: [CommonModule, UiIcon, WorkflowNodeIcon, AnnotationEditor, NoteMarkdown],
  templateUrl: './workflow-graph.component.html',
  styleUrl: './workflow-graph.component.scss',
})
export class WorkflowGraph implements DoCheck, AfterViewInit, OnDestroy {
  @Input() public handlers: WorkflowSignalHandler[] = [];
  @Output() public handlerSelected = new EventEmitter<string>();
  @Input() public steps: WorkflowStep[] = [];
  @Input() public debug?: DebugSession;
  private debugView?: Point;

  public focusDebugNode(id: string): void {
    const node = this.view.nodes.find((item) => item.key === id);
    const el = this.viewport?.nativeElement;
    if (!node || !el) return;
    this.debugView ??= { ...this.pan };
    this.pan = {
      x: el.clientWidth / 2 - (node.x + NODE_WIDTH / 2) * this.zoom,
      y: el.clientHeight / 2 - (node.y + NODE_HEIGHT / 2) * this.zoom,
    };
  }

  public restoreDebugView(): void {
    if (this.debugView) this.pan = this.debugView;
    this.debugView = undefined;
  }

  public debugLabel(id: string): string {
    if (this.debug?.state?.current_node === id) return '▷ ' + this.debug.state.status;
    const latest = this.debug?.state?.history
      ?.slice()
      .reverse()
      .find((step) => step.node_id === id);
    if (latest?.stale) return '↻ Stale';
    return latest?.status === 'completed' ? '✓ Completed' : latest?.status || '○ Pending';
  }

  @Input() public nodeErrors: Record<string, string> = {};
  @Input() public positions: Record<string, Point> = {};
  @Input() public workflowKey = '';
  @Input() public attributionRevision = 0;
  @Input() public attributionVersion = 0;
  @Input() public persisted = false;
  private readonly api = inject(WorkflowApiService);
  private attributionContext = '';
  private attribution?: Promise<Record<string, NodeAttribution>>;
  private hoverTarget?: HTMLElement;
  private focusTarget?: HTMLElement;
  private activeAnchor?: HTMLElement;
  private closeTimer?: ReturnType<typeof setTimeout>;
  private clock?: ReturnType<typeof setInterval>;
  public readonly tooltipId = 'node-attribution-' + crypto.randomUUID();
  public tooltip?: { key: string; x: number; y: number; lines: string[] };

  public showAttribution(anchor: HTMLElement, focus: boolean): void {
    if (anchor.classList.contains('synthetic-node')) return;
    if (focus) this.focusTarget = anchor;
    else this.hoverTarget = anchor;
    this.openAttribution(anchor);
  }

  public leaveAttribution(
    anchor: HTMLElement,
    focus: boolean,
    event: MouseEvent | FocusEvent,
  ): void {
    if (event.relatedTarget instanceof Node && anchor.contains(event.relatedTarget)) return;
    if (focus) this.focusTarget = undefined;
    else this.hoverTarget = undefined;
    this.scheduleTooltipClose();
  }

  public holdTooltip(): void {
    clearTimeout(this.closeTimer);
  }

  public scheduleTooltipClose(): void {
    this.holdTooltip();
    this.closeTimer = setTimeout(() => {
      const target = this.hoverTarget || this.focusTarget;
      if (target) this.openAttribution(target);
      else this.dismissTooltip();
      this.cdr.markForCheck();
    }, 150);
  }

  @HostListener('document:keydown.escape')
  public dismissTooltip(): void {
    this.focusTarget = undefined;
    this.hoverTarget = undefined;
    this.hideTooltip();
  }

  private hideTooltip(): void {
    this.holdTooltip();
    clearInterval(this.clock);
    this.activeAnchor = undefined;
    this.tooltip = undefined;
  }

  private openAttribution(anchor: HTMLElement): void {
    this.holdTooltip();
    const key = anchor.dataset['nodeId'];
    if (!key || anchor.classList.contains('synthetic-node')) return;
    if (this.activeAnchor === anchor && this.tooltip?.key === key) return;
    this.hideTooltip();
    this.activeAnchor = anchor;
    const rect = anchor.getBoundingClientRect();
    const width = Math.min(320, window.innerWidth - 16);
    const x = Math.max(8, Math.min(rect.left, window.innerWidth - width - 8));
    const y = rect.bottom + 88 < window.innerHeight ? rect.bottom + 4 : Math.max(8, rect.top - 80);
    const tip = (this.tooltip = {
      key,
      x,
      y,
      lines: [this.persisted ? 'Loading authorship…' : 'Unsaved'],
    });
    if (!this.persisted) return;
    const pending = (this.attribution ??= this.api.nodeAttribution(
      this.workflowKey,
      this.attributionVersion,
    ));
    void pending
      .then((records) => {
        if (this.tooltip !== tip) return;
        const record = Object.hasOwn(records, key) ? records[key] : undefined;

        const refresh = () => {
          tip.lines = record ? attributionLines(record, new Date()) : ['Unsaved'];
          this.cdr.markForCheck();
        };
        refresh();
        this.clock = setInterval(refresh, 15000);
      })
      .catch(() => {
        if (this.attribution === pending) this.attribution = undefined;
        if (this.tooltip === tip) {
          tip.lines = ['Authorship unavailable'];
          this.cdr.markForCheck();
        }
      });
  }

  @Input() public selected?: WorkflowStep;
  @Input() public editable = false;
  @Input() public palette: Array<{ type: string; label: string }> = [];
  @Output() public selectedNode = new EventEmitter<StepLocation>();
  @Output() public insertNode = new EventEmitter<StepLocation>();
  @Output() public duplicateNode = new EventEmitter<StepLocation>();
  @Output() public deleteNode = new EventEmitter<StepLocation>();
  @Output() public moveNode = new EventEmitter<{ from: StepLocation; to: StepLocation }>();
  @Output() public addBranch = new EventEmitter<WorkflowStep>();
  @Output() public layoutChanged = new EventEmitter<Record<string, Point>>();
  @ViewChild('viewport') public viewport?: ElementRef<HTMLElement>;
  private readonly cdr = inject(ChangeDetectorRef);
  public scene: CanvasScene = { nodes: [], edges: [] };
  @Input() public layout?: CanvasLayout;
  @Input() public annotationsHidden = false;
  @Output() public annotationsChanged = new EventEmitter<CanvasLayout>();
  @ViewChild(AnnotationEditor) private annotationEditor!: AnnotationEditor;
  public readonly tones = annotationColors;
  private overrides = new Map<string, boolean>();
  public view = projectCanvas(this.scene);
  private previousLayout?: CanvasLayout;
  private hidden = false;

  private refresh(layout = this.layout): void {
    this.view = projectCanvas(
      this.scene,
      this.annotationsHidden ? undefined : layout,
      this.overrides,
    );
  }

  public openAnnotation(kind: 'note' | 'section', original?: CanvasNote | CanvasSection): void {
    const el = this.viewport?.nativeElement;
    if (!el || !this.editable) return;
    this.dismissTooltip();
    this.annotationEditor.open(
      kind,
      this.scene.nodes,
      {
        x: (el.clientWidth / 2 - this.pan.x) / this.zoom,
        y: (el.clientHeight / 2 - this.pan.y) / this.zoom,
      },
      original,
    );
  }

  public saveAnnotations(layout: CanvasLayout): void {
    if (!this.editable) return;
    this.dismissTooltip();
    const added = layout.notes?.find(
      (n) =>
        !this.layout?.notes?.some((previous) => previous.id === n.id && previous.pin === n.pin),
    );
    if (added?.pin) {
      const section = layout.sections?.find((s) => s.members.includes(added.pin!));
      if (section) {
        this.overrides.delete(section.id);
        layout.sections = layout.sections?.map((s) =>
          s === section ? { ...s, collapsed: false } : s,
        );
      }
    }
    for (const id of this.overrides.keys()) {
      if (!layout.sections?.some((section) => section.id === id)) this.overrides.delete(id);
    }
    this.annotationsChanged.emit(layout);
    if (added) this.scheduleFit();
  }

  public toggleSection(section: CanvasSection): void {
    if (!this.editable) {
      this.overrides.set(section.id, !section.collapsed);
      this.refresh();
      return;
    }
    this.overrides.delete(section.id);
    this.saveAnnotations({
      positions: {},
      ...this.layout,
      sections: this.layout?.sections?.map((s) =>
        s.id === section.id ? { ...s, collapsed: !section.collapsed } : s,
      ),
    });
  }
  private signature = '';
  private sourceSteps?: WorkflowStep[];
  private documentKey = '';
  private topology = '';
  private frame = 0;
  public zoom = 1;
  public pan: Point = { x: 60, y: 180 };
  public space = false;
  public moving?: StepLocation;
  public gesture?: {
    pointer: number;
    start: Point;
    origin: Point;
    node?: CanvasNode;
    moved: boolean;
    annotation?:
      | { note: CanvasNote; resize: boolean; preview?: CanvasLayout }
      | { nodes: { node: CanvasNode; origin: Point }[] };
  };
  private suppressClick = false;

  public ngDoCheck(): void {
    const context = JSON.stringify([
      this.workflowKey,
      this.attributionVersion,
      this.attributionRevision,
      this.persisted,
    ]);
    if (context !== this.attributionContext) {
      const sameDocument = this.documentKey === this.workflowKey;
      const anchor = sameDocument ? this.activeAnchor : undefined;
      this.attributionContext = context;
      this.attribution = undefined;
      this.hideTooltip();
      if (anchor && anchor.isConnected) this.openAttribution(anchor);
      if (!sameDocument) {
        this.hoverTarget = undefined;
        this.focusTarget = undefined;
      }
    }
    // Include object replacement, so connection targets never keep stale arrays
    // after save/reload. Pointer movement changes only scene coordinates.
    const signature = JSON.stringify([this.workflowKey, this.steps, this.positions, this.handlers]);
    if (signature !== this.signature || this.sourceSteps !== this.steps) {
      const count = this.scene.nodes.length;
      this.sourceSteps = this.steps;
      this.signature = signature;
      if (this.gesture?.annotation || this.gesture?.node) this.cancelGesture();
      this.scene = buildCanvas(this.steps, this.positions, this.handlers);
      if (this.documentKey !== this.workflowKey) {
        this.overrides.clear();
        this.annotationEditor?.dialog?.nativeElement.close();
      }
      this.refresh();
      const topology = JSON.stringify([
        this.scene.nodes.map((node) => node.key),
        this.scene.edges.map((edge) => [edge.from, edge.to]),
      ]);
      if (count !== this.scene.nodes.length || topology !== this.topology) this.scheduleFit();
      this.topology = topology;
      this.moving = undefined;
      if (this.documentKey !== this.workflowKey) {
        this.documentKey = this.workflowKey;
        this.cancelGesture();
        this.scheduleFit();
      }
    }
    if (this.previousLayout !== this.layout || this.annotationsHidden !== this.hidden) {
      if (this.gesture?.annotation) this.cancelGesture();
      this.previousLayout = this.layout;
      this.hidden = this.annotationsHidden;
      this.refresh();
    }
    if (!this.editable) {
      this.moving = undefined;
      if (this.gesture?.node || this.gesture?.annotation) this.cancelGesture();
    }
  }

  public highlighted = '';
  private pendingNode = '';
  private highlightTimer?: ReturnType<typeof setTimeout>;

  public constructor() {
    const router = inject(Router, { optional: true });
    effect(() => {
      if (!router?.lastSuccessfulNavigation()) return;
      this.pendingNode = router.parseUrl(router.url).queryParamMap.get('node') || '';
      if (this.pendingNode) this.scheduleFit();
    });
  }

  private focusSpotlightResult(): boolean {
    const viewport = this.viewport?.nativeElement;
    const node = this.scene.nodes.find((n) => n.key === this.pendingNode);
    if (!node || !viewport || this.gesture) return false;
    this.pendingNode = '';
    this.zoom = 1;
    this.pan = {
      x: (viewport.clientWidth - NODE_WIDTH) / 2 - node.x,
      y: (viewport.clientHeight - NODE_HEIGHT) / 2 - node.y,
    };
    this.highlighted = node.key;
    clearTimeout(this.highlightTimer);
    this.highlightTimer = setTimeout(() => {
      this.highlighted = '';
      this.cdr.markForCheck();
    }, 2700);
    return true;
  }

  public ngAfterViewInit(): void {
    this.scheduleFit();
  }

  public ngOnDestroy(): void {
    clearTimeout(this.highlightTimer);
    this.dismissTooltip();
    cancelAnimationFrame(this.frame);
  }

  private scheduleFit(): void {
    cancelAnimationFrame(this.frame);
    this.frame = requestAnimationFrame(() => {
      if (!this.focusSpotlightResult()) this.center();
      this.cdr.markForCheck();
    });
  }

  public labelForNode(step: WorkflowStep): string {
    if (step.integration?.operation === 'slack-send') return 'Slack';
    return this.palette.find((item) => item.type === step.type)?.label || step.type;
  }
  public readonly nodeAccent = workflowNodeAccent;

  public trackNode(_index: number, node: CanvasNode): string {
    return node.key;
  }

  public trackEdge(_index: number, edge: CanvasEdge): string {
    return edge.key;
  }

  public geometry(edge: CanvasEdge): ReturnType<typeof edgeGeometry> {
    return edgeGeometry(this.view.anchors.get(edge.from)!, this.view.anchors.get(edge.to)!);
  }

  public get transform(): string {
    return `translate(${this.pan.x}px, ${this.pan.y}px) scale(${this.zoom})`;
  }

  public onWheel(event: WheelEvent): void {
    const body = (event.target as HTMLElement).closest('.note-body');
    if (body && !event.ctrlKey && !event.metaKey && body.scrollHeight > body.clientHeight) return;
    event.preventDefault();
    this.dismissTooltip();
    if (this.gesture) return;
    const factor =
      event.deltaMode === 1
        ? 16
        : event.deltaMode === 2
          ? this.viewport!.nativeElement.clientHeight
          : 1;
    if (event.ctrlKey || event.metaKey) {
      const rect = this.viewport!.nativeElement.getBoundingClientRect();
      this.setZoom(this.zoom * Math.exp(-event.deltaY * factor * 0.008), {
        x: event.clientX - rect.left,
        y: event.clientY - rect.top,
      });
    } else
      this.pan = { x: this.pan.x - event.deltaX * factor, y: this.pan.y - event.deltaY * factor };
  }

  private setZoom(value: number, anchor?: Point): void {
    const element = this.viewport?.nativeElement;
    if (!element) return;
    const next = Math.max(0.15, Math.min(2.5, value));
    this.pan = zoomAt(
      this.pan,
      this.zoom,
      next,
      anchor ?? { x: element.clientWidth / 2, y: element.clientHeight / 2 },
    );
    this.zoom = next;
  }

  public changeZoom(delta: number): void {
    if (!this.gesture) this.setZoom(Math.round((this.zoom + delta) * 100) / 100);
  }

  public resetZoom(): void {
    this.setZoom(1);
  }

  public center(): void {
    const viewport = this.viewport?.nativeElement;
    if (!viewport || !this.scene.nodes.length || this.gesture) return;
    const boxes = [
      ...this.view.nodes.map((n) => ({ x: n.x, y: n.y, width: NODE_WIDTH, height: NODE_HEIGHT })),
      ...this.view.notes,
      ...this.view.sections,
    ];
    const minX = Math.min(...boxes.map((n) => n.x)),
      minY = Math.min(...boxes.map((n) => n.y));
    const maxX = Math.max(...boxes.map((n) => n.x + n.width)),
      maxY = Math.max(...boxes.map((n) => n.y + n.height));
    this.zoom = Math.max(
      0.15,
      Math.min(
        1,
        (viewport.clientWidth - 96) / (maxX - minX),
        (viewport.clientHeight - 96) / (maxY - minY),
      ),
    );
    this.pan = {
      x: (viewport.clientWidth - (maxX - minX) * this.zoom) / 2 - minX * this.zoom,
      y: (viewport.clientHeight - (maxY - minY) * this.zoom) / 2 - minY * this.zoom,
    };
  }

  public autoLayout(): void {
    if (!this.editable) return;
    this.cancelGesture();
    this.positions = {};
    this.scene = buildCanvas(this.steps, {}, this.handlers);
    this.positions = layoutPositions(this.scene);
    this.refresh();
    this.layoutChanged.emit(this.positions);
    this.scheduleFit();
  }

  public startPointer(event: PointerEvent, node?: CanvasNode): void {
    if ((event.button !== 0 && event.button !== 1) || this.gesture) return;
    if (
      !node &&
      !this.space &&
      event.button !== 1 &&
      (event.target as HTMLElement).closest('button, article')
    )
      return;
    if (
      node &&
      !this.space &&
      event.button !== 1 &&
      (!this.editable || (event.target as HTMLElement).closest('.node-actions'))
    )
      return;
    event.stopPropagation();
    if (this.space || event.button === 1 || !node) event.preventDefault();
    if (!node) this.viewport?.nativeElement.focus({ preventScroll: true });
    const dragged =
      this.space || event.button === 1 || !node
        ? undefined
        : this.scene.nodes.find((current) => current.key === node.key);
    this.gesture = {
      pointer: event.pointerId,
      start: { x: event.clientX, y: event.clientY },
      origin: dragged ? { x: dragged.x, y: dragged.y } : { ...this.pan },
      node: dragged,
      moved: false,
    };
    this.suppressClick = false;
  }

  public startAnnotation(event: PointerEvent, item: CanvasNote | SectionBox, resize = false): void {
    if (this.space || event.button !== 0) return;
    event.stopPropagation();
    if (!this.editable || this.gesture || (event.target as HTMLElement).closest('button')) return;
    this.dismissTooltip();
    this.gesture = {
      pointer: event.pointerId,
      start: { x: event.clientX, y: event.clientY },
      origin: { x: 0, y: 0 },
      moved: false,
      annotation:
        'nodes' in item
          ? { nodes: item.nodes.map((node) => ({ node, origin: { x: node.x, y: node.y } })) }
          : { note: item, resize },
    };
  }

  public movePointer(event: PointerEvent): void {
    if (this.gesture && this.tooltip) this.dismissTooltip();
    const gesture = this.gesture;
    if (!gesture || gesture.pointer !== event.pointerId) return;
    const dx = event.clientX - gesture.start.x,
      dy = event.clientY - gesture.start.y;
    if (!gesture.moved && Math.hypot(dx, dy) < 4) return;
    gesture.moved = true;
    this.suppressClick = true;
    this.viewport?.nativeElement.setPointerCapture(event.pointerId);
    event.preventDefault();
    const action = gesture.annotation;
    if (action) {
      const x = Math.round(dx / this.zoom),
        y = Math.round(dy / this.zoom);

      const limit = (v: number) => Math.max(-100000, Math.min(100000, v));
      if ('nodes' in action) {
        for (const { node, origin } of action.nodes) {
          node.x = limit(origin.x + x);
          node.y = limit(origin.y + y);
        }
        this.refresh();
      } else {
        const note = action.note;
        const change = action.resize
          ? {
              width: Math.min(720, Math.max(180, note.width + x)),
              height: Math.min(640, Math.max(96, note.height + y)),
            }
          : { position: { x: limit(note.position.x + x), y: limit(note.position.y + y) } };
        action.preview = {
          positions: {},
          ...this.layout,
          notes: this.layout?.notes?.map((n) => (n.id === note.id ? { ...note, ...change } : n)),
        };
        this.refresh(action.preview);
      }
    } else if (gesture.node) {
      gesture.node.x = Math.max(-100000, Math.min(100000, gesture.origin.x + dx / this.zoom));
      gesture.node.y = Math.max(-100000, Math.min(100000, gesture.origin.y + dy / this.zoom));
      this.refresh();
    } else this.pan = { x: gesture.origin.x + dx, y: gesture.origin.y + dy };
    this.cdr.markForCheck();
  }

  @HostListener('document:pointerup', ['$event'])
  public finishPointer(event: PointerEvent): void {
    const gesture = this.gesture;
    if (!gesture || gesture.pointer !== event.pointerId) return;
    this.gesture = undefined;
    if (this.viewport?.nativeElement.hasPointerCapture(event.pointerId))
      this.viewport.nativeElement.releasePointerCapture(event.pointerId);
    if (!gesture.moved || !this.editable) return;
    if (gesture.annotation) {
      this.suppressClick = false;
      if ('nodes' in gesture.annotation) this.layoutChanged.emit(layoutPositions(this.scene));
      else if (gesture.annotation.preview) this.saveAnnotations(gesture.annotation.preview);
    } else if (gesture.node) {
      const section = droppedInSection(gesture.node, this.view.sections);
      const positions = layoutPositions(this.scene);
      if (!section) this.layoutChanged.emit(positions);
      else
        this.saveAnnotations({
          ...this.layout,
          positions,
          sections: this.layout?.sections?.map((s) =>
            s.id === section.id ? { ...s, members: [...s.members, gesture.node!.key] } : s,
          ),
        });
    }
  }

  public cancelGesture(): void {
    const gesture = this.gesture;
    if (gesture?.node) Object.assign(gesture.node, gesture.origin);
    if (gesture?.annotation && 'nodes' in gesture.annotation)
      for (const { node, origin } of gesture.annotation.nodes) Object.assign(node, origin);
    if (gesture?.annotation || gesture?.node) this.refresh();
    this.gesture = undefined;
    if (gesture && this.viewport?.nativeElement.hasPointerCapture(gesture.pointer))
      this.viewport.nativeElement.releasePointerCapture(gesture.pointer);
  }

  public select(event: MouseEvent, node: CanvasNode): void {
    if (this.suppressClick) {
      this.suppressClick = false;
      event.preventDefault();
      event.stopPropagation();
      return;
    }
    if (node.handler) this.handlerSelected.emit(node.handler.id);
    else if (node.location) this.selectedNode.emit(node.location);
  }

  public insert(edge: CanvasEdge): void {
    if (!this.editable || !edge.insert) return;
    if (this.moving) {
      this.moveNode.emit({ from: this.moving, to: edge.insert });
      this.moving = undefined;
    } else this.insertNode.emit(edge.insert);
  }

  public nudge(event: KeyboardEvent, node: CanvasNode): void {
    if (
      !this.editable ||
      !event.altKey ||
      !['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(event.key)
    )
      return;
    node = this.scene.nodes.find((current) => current.key === node.key) ?? node;
    event.preventDefault();
    event.stopPropagation();
    const delta = event.shiftKey ? 40 : 10;
    node.x = Math.max(
      -100000,
      Math.min(
        100000,
        node.x + (event.key === 'ArrowRight' ? delta : event.key === 'ArrowLeft' ? -delta : 0),
      ),
    );
    node.y = Math.max(
      -100000,
      Math.min(
        100000,
        node.y + (event.key === 'ArrowDown' ? delta : event.key === 'ArrowUp' ? -delta : 0),
      ),
    );
    this.layoutChanged.emit(layoutPositions(this.scene));
  }

  @HostListener('document:keydown', ['$event']) public keyDown(event: KeyboardEvent): void {
    if ((event.target as HTMLElement).closest('input, textarea, select, [contenteditable="true"]'))
      return;
    if (
      event.code === 'Space' &&
      this.viewport?.nativeElement.contains(document.activeElement) &&
      !(event.target as HTMLElement).closest('button, a')
    ) {
      event.preventDefault();
      this.space = true;
    }
    if (event.key === 'Escape') {
      this.cancelGesture();
      this.moving = undefined;
    }
  }

  @HostListener('document:keyup', ['$event']) public keyUp(event: KeyboardEvent): void {
    if (event.code === 'Space') this.space = false;
  }

  @HostListener('window:blur') public blur(): void {
    this.space = false;
    this.cancelGesture();
  }
}

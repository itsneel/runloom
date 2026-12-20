import {
  ChangeDetectorRef,
  inject,
  Component,
  ElementRef,
  EventEmitter,
  Input,
  Output,
  ViewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import type {
  AnnotationColor,
  CanvasLayout,
  CanvasNote,
  CanvasSection,
} from '../../../../core/models/workflow.types';
import type { CanvasNode, Point } from './canvas-layout';
import { NODE_HEIGHT, NODE_WIDTH } from './canvas-layout';

export const annotationColors = {
  amber: '#e6a422',
  mint: '#0aaf88',
  blue: '#3889f5',
  violet: '#8665ef',
  rose: '#e7668c',
  slate: '#8493aa',
};

@Component({
  selector: 'runloom-annotation-editor',
  imports: [FormsModule],
  templateUrl: './annotation-editor.component.html',
  styleUrl: './annotation-editor.component.scss',
})
export class AnnotationEditor {
  @Input() public layout?: CanvasLayout;
  @Input() public editable = false;
  @Output() public changed = new EventEmitter<CanvasLayout>();
  @ViewChild('dialog') public dialog!: ElementRef<HTMLDialogElement>;
  public readonly colors = Object.keys(annotationColors) as AnnotationColor[];
  public readonly tones = annotationColors;
  public kind: 'section' | 'note' = 'note';
  public original?: CanvasNote | CanvasSection;
  public title = '';
  public color: AnnotationColor = 'amber';
  public body = '';
  public pin = '';
  public members = new Set<string>();
  public choices: { key: string; label: string; disabled: boolean }[] = [];
  private readonly cdr = inject(ChangeDetectorRef);
  private center!: Point;
  private nodes: CanvasNode[] = [];

  public open(
    kind: 'section' | 'note',
    nodes: CanvasNode[],
    center: Point,
    original?: CanvasNote | CanvasSection,
  ): void {
    this.nodes = nodes;
    this.center = center;
    this.kind = kind;
    this.original = original;
    this.title = original?.title ?? '';
    this.color = original?.color ?? (kind === 'note' ? 'amber' : 'violet');
    this.body = original && 'position' in original ? (original.body ?? '') : '';
    this.pin = original && 'position' in original ? (original.pin ?? '') : '';
    this.members = new Set(original && 'members' in original ? original.members : []);
    const taken = new Set(
      this.layout?.sections?.filter((s) => s.id !== original?.id).flatMap((s) => s.members),
    );
    this.choices = nodes
      .filter((n) => n.kind !== 'join' && n.kind !== 'finish')
      .map((n) => ({
        key: n.key,
        label: n.step?.name || n.label || (n.kind === 'trigger' ? 'Trigger' : n.key),
        disabled: taken.has(n.key),
      }));
    this.cdr.detectChanges();
    this.dialog.nativeElement.showModal();
    this.dialog.nativeElement.querySelector('input')?.focus();
  }

  private position(old?: CanvasNote): Point {
    if (old && (old.pin ?? '') === this.pin) return old.position;
    if (this.pin)
      return { x: (NODE_WIDTH - (old?.width ?? 268)) / 2, y: -(old?.height ?? 128) - 108 };
    const origin = this.nodes.find((n) => n.key === old?.pin);
    if (origin && old) return { x: origin.x + old.position.x, y: origin.y + old.position.y };
    const offset = ((this.layout?.notes?.length ?? 0) % 6) * 20;
    return { x: this.center.x - 134 + offset, y: this.center.y - NODE_HEIGHT / 2 - 192 + offset };
  }

  public submit(action: 'save' | 'remove' | 'duplicate'): void {
    if (!this.editable) return;
    const layout = { positions: {}, ...this.layout };
    const old = this.original;
    const title = this.title.trim();
    if (action !== 'remove' && (!title || (this.kind === 'section' && !this.members.size))) return;
    const id = action === 'save' && old ? old.id : this.kind + '-' + crypto.randomUUID();
    const color = this.color;
    if (this.kind === 'note') {
      const prior = old && 'position' in old ? old : undefined;
      const notes = [...(layout.notes ?? [])];
      const index = notes.findIndex((n) => n.id === id);
      if (action === 'remove') layout.notes = notes.filter((n) => n.id !== old?.id);
      else {
        if (index < 0 && notes.length >= 100) return;
        const position = { ...this.position(prior) };
        if (action === 'duplicate') {
          position.x += 32;
          position.y += 32;
        }
        for (const axis of ['x', 'y'] as const)
          position[axis] = Math.max(-100000, Math.min(100000, Math.round(position[axis])));
        notes[index < 0 ? notes.length : index] = {
          id,
          title,
          color,
          body: this.body,
          position,
          width: prior?.width ?? 268,
          height: prior?.height ?? 128,
          ...(this.pin ? { pin: this.pin } : {}),
        };
        layout.notes = notes;
      }
    } else {
      const sections = (layout.sections ?? []).filter((s) => s.id !== old?.id);
      if (action !== 'remove') {
        if (sections.length >= 50) return;
        sections.push({
          id,
          title,
          color,
          members: [...this.members],
          collapsed: !!(old && 'members' in old && old.collapsed),
        });
      }
      layout.sections = sections;
    }
    this.dialog.nativeElement.close();
    this.changed.emit(layout);
  }
}

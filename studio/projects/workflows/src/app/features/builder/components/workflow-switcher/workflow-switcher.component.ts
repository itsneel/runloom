import { Component, EventEmitter, Input, Output, ViewChild, ElementRef } from '@angular/core';
import { UiIcon } from '@runloom/studio-platform';
import type { DefinitionSummary, WorkflowProject } from '../../../../core/models/workflow.types';

@Component({
  selector: 'runloom-workflow-switcher',
  imports: [UiIcon],
  templateUrl: './workflow-switcher.component.html',
  styleUrl: './workflow-switcher.component.scss',
})
export class WorkflowSwitcher {
  @Input({ required: true }) definitions: DefinitionSummary[] = [];
  @Input({ required: true }) projects: WorkflowProject[] = [];
  @Input({ required: true }) currentId = '';
  @Input() disabled = false;
  @Output() selected = new EventEmitter<string>();
  @ViewChild('panel') panel!: ElementRef<HTMLElement>;
  @ViewChild('search') search!: ElementRef<HTMLInputElement>;

  options: { id: string; name: string; project: string; retired?: boolean; duplicate: boolean }[] =
    [];
  active = 0;
  expanded = false;

  prepare(trigger: HTMLButtonElement) {
    const panel = this.panel.nativeElement;
    if (panel.matches(':popover-open')) return;
    const rect = trigger.getBoundingClientRect();
    const top = rect.bottom + 8;
    panel.style.left =
      Math.max(8, Math.min(rect.left, document.documentElement.clientWidth - 360)) + 'px';
    panel.style.top = top + 'px';
    panel.style.maxHeight = `min(400px, calc(100dvh - ${top + 12}px))`;
    this.search.nativeElement.value = '';
    this.filter('');
  }

  filter(value: string) {
    const query = value.trim().toLowerCase();
    const projects = new Map(this.projects.map((p) => [p.id, p.name]));
    const counts = new Map<string, number>();
    for (const d of this.definitions) {
      const key = d.project_id + '/' + d.name;
      counts.set(key, (counts.get(key) ?? 0) + 1);
    }
    this.options = this.definitions
      .map((d) => ({
        id: d.id,
        name: d.name || d.id,
        retired: d.retired,
        project: projects.get(d.project_id) ?? 'General',
        duplicate: counts.get(d.project_id + '/' + d.name)! > 1,
      }))
      .filter((d) => `${d.name} ${d.project} ${d.id}`.toLowerCase().includes(query));
    this.active = Math.max(
      0,
      this.options.findIndex((d) => d.id !== this.currentId),
    );
    this.panel.nativeElement.querySelector('[role=listbox]')!.scrollTop = 0;
  }

  navigate(event: KeyboardEvent, trigger: HTMLButtonElement) {
    if (event.isComposing) return;
    if (event.key === 'Escape' || event.key === 'Tab') {
      if (event.key === 'Escape') {
        event.preventDefault();
        event.stopPropagation();
      }
      this.panel.nativeElement.hidePopover();
      trigger.focus();
      return;
    }
    if (!this.options.length) return;
    if (event.key === 'Enter') {
      event.preventDefault();
      this.choose(this.options[this.active].id);
    } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      const count = this.options.length;
      this.active = (this.active + (event.key === 'ArrowDown' ? 1 : -1) + count) % count;
      this.panel.nativeElement
        .querySelector('#workflow-option-' + this.active)
        ?.scrollIntoView({ block: 'nearest' });
    }
  }

  choose(id: string) {
    if (this.disabled) return;
    this.panel.nativeElement.hidePopover();
    if (id !== this.currentId) this.selected.emit(id);
  }
}

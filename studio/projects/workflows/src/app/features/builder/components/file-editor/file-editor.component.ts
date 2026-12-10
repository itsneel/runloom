import type { StorageChoice } from '../../state/team-storage';
import { Component, EventEmitter, Input, Output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { WorkflowStep } from '../../../../core/models/workflow.types';

@Component({
  selector: 'runloom-file-editor',
  imports: [FormsModule],
  templateUrl: './file-editor.component.html',
  styleUrl: './file-editor.component.scss',
})
export class FileEditor {
  @Input({ required: true }) step!: WorkflowStep;
  @Output() changed = new EventEmitter<void>();
  extensionText?: string;
  sizeInBytes(mb: number | null): number | undefined {
    return mb === null ? undefined : Math.round(mb * 1_000_000);
  }
  updateExtensions(file: NonNullable<WorkflowStep['file']>, text: string): void {
    this.extensionText = text;
    const extensions = text
      .split(',')
      .map((value) => value.trim())
      .filter(Boolean);
    file.allowed_extensions = extensions;
    this.changed.emit();
  }
  @Input() connections: StorageChoice[] = [];
  get existingFiles(): boolean {
    return !!this.connections.find((c) => c.id === this.step.file?.connection_id)?.existing_files;
  }
}

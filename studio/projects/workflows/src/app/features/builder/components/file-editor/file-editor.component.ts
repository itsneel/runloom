import { Component, EventEmitter, Input, Output, inject } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { AsyncPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { AuthService } from '@runloom/studio-platform';
import { WorkflowStep } from '../../../../core/models/workflow.types';
import { catchError, of } from 'rxjs';

@Component({
  selector: 'runloom-file-editor',
  imports: [FormsModule, AsyncPipe],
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
    const extensions = text.split(',').map(value => value.trim()).filter(Boolean);
    file.allowed_extensions = extensions.length ? extensions : undefined;
    this.changed.emit();
  }
  private readonly auth = inject(AuthService);
  readonly connections = inject(HttpClient)
    .get<{ items: { id: string; provider: string }[] }>(
      '/api/v1/studio/orgs/' +
        encodeURIComponent(this.auth.organizationId()) +
        '/teams/' +
        encodeURIComponent(this.auth.teamId()) +
        '/storage-connections',
    )
    .pipe(catchError(() => of(null)));
}

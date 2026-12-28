import { Component, EventEmitter, Input, Output, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TableAction } from '@runloom/studio-platform';
import { OrganizationMetadata, PlatformApi } from '../../services/platform-api';
import { PlatformAccess } from '../../../../core/api/platform-access.service';

@Component({
  selector: 'runloom-organization-deletion',
  imports: [FormsModule, TableAction],
  templateUrl: './organization-deletion.component.html',
  styleUrl: './organization-deletion.component.scss',
})
export class OrganizationDeletion {
  @Input({ required: true }) public organization!: OrganizationMetadata;
  @Input() public disabled = false;
  @Output() public readonly changed = new EventEmitter<{ status: string; error?: string }>();
  public readonly busy = signal(false);
  public confirmation = '';
  public reason = '';
  private readonly api = inject(PlatformApi);
  private readonly access = inject(PlatformAccess);

  public open(dialog: HTMLDialogElement): void {
    this.confirmation = '';
    this.reason = '';
    dialog.showModal();
  }

  public valid(): boolean {
    const length = new TextEncoder().encode(this.reason.trim()).length;
    return (
      this.access.canDeleteOrganizations() &&
      !this.disabled &&
      !this.busy() &&
      !this.organization.deletion_running &&
      this.confirmation === this.organization.id &&
      length >= 3 &&
      length <= 300
    );
  }

  public async submit(dialog: HTMLDialogElement): Promise<void> {
    if (!this.valid()) return;
    this.busy.set(true);
    try {
      const result = await this.api.deleteOrganization(
        this.organization.id,
        this.confirmation,
        this.reason.trim(),
      );
      this.changed.emit(result);
    } catch (error) {
      this.changed.emit({
        status: 'unknown',
        error:
          (error as Error).message || 'Check the organization directory before retrying deletion.',
      });
    } finally {
      this.busy.set(false);
      dialog.close();
    }
  }
}

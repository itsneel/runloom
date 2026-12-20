import { CommonModule } from '@angular/common';
import {
  Component,
  EventEmitter,
  Input,
  Output,
  OnChanges,
  OnInit,
  OnDestroy,
  ChangeDetectorRef,
  inject,
} from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import { AuthService } from '@runloom/studio-platform';
import { FormsModule } from '@angular/forms';
import { WorkflowApiService } from '../../../../core/api/workflow-api.service';
import type { WorkflowStep } from '../../../../core/models/workflow.types';
import type { IntegrationOperation } from '../../../../core/models/integration.types';

@Component({
  selector: 'runloom-integration-editor',
  imports: [CommonModule, FormsModule],
  templateUrl: './integration-editor.component.html',
  styleUrl: './integration-editor.component.scss',
})
export class IntegrationEditor implements OnChanges, OnInit, OnDestroy {
  @Input({ required: true }) public step!: WorkflowStep;
  @Input() public editable = false;
  @Output() public changed = new EventEmitter<void>();
  private readonly api = inject(WorkflowApiService);
  private readonly cd = inject(ChangeDetectorRef);
  private readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private destroyed = false;
  private connectionRequest = 0;
  public connections: Array<{ id: string; name: string }> = [];
  public connectionError = '';

  public async loadConnections(): Promise<void> {
    const request = ++this.connectionRequest;
    this.connectionError = '';
    this.connections = [];
    try {
      const org = encodeURIComponent(this.auth.organizationId());
      const team = encodeURIComponent(this.auth.teamId());
      const result = await firstValueFrom(
        this.http.get<{
          items: Array<{ id: string; name: string; provider: string; enabled: boolean }>;
        }>(`/api/v1/studio/orgs/${org}/teams/${team}/connections`),
      );
      if (!this.destroyed && request === this.connectionRequest)
        this.connections = result.items.filter((c) => c.enabled && c.provider === 'slack');
    } catch {
      if (!this.destroyed && request === this.connectionRequest)
        this.connectionError = 'Could not load Slack connections.';
    } finally {
      if (!this.destroyed) this.cd.markForCheck();
    }
  }

  public useConnection(id: string): void {
    delete this.config.secret;
    this.config.connection_id = id;
    this.changed.emit();
  }

  public get missingConnection(): boolean {
    return (
      !!this.config.connection_id &&
      !this.connections.some((c) => c.id === this.config.connection_id)
    );
  }
  public operations: IntegrationOperation[] = [];
  public loading = false;
  public error = '';

  public get config(): NonNullable<WorkflowStep['integration']> {
    return this.step.integration!;
  }

  public get selected(): IntegrationOperation | undefined {
    return this.operations.find((op) => op.id === this.config.operation);
  }

  public ngOnInit(): void {
    void this.load();
  }

  public ngOnChanges(): void {
    if (this.config.operation === 'slack-send') void this.loadConnections();
  }

  public ngOnDestroy(): void {
    this.destroyed = true;
  }

  public async load(): Promise<void> {
    this.loading = true;
    this.error = '';
    try {
      const catalog = await this.api.nodeCatalog();
      if (!Array.isArray(catalog.integrations)) throw new Error('Integration catalog unavailable');
      if (!this.destroyed) this.operations = catalog.integrations;
    } catch {
      if (!this.destroyed)
        this.error = 'Could not load integrations. Check the workflow service and retry.';
    } finally {
      if (!this.destroyed) {
        this.loading = false;
        this.cd.markForCheck();
      }
    }
  }

  public select(id: string): void {
    if (!this.editable) return;
    delete this.config.connection_id;
    if (id === 'slack-send') {
      delete this.config.secret;
      this.config.connection_id = '';
      void this.loadConnections();
    }
    this.config.operation = id;
    this.config.parameters = {};
    for (const p of this.selected?.parameters ?? [])
      this.config.parameters[p.name] = p.type === 'array' ? [] : '';
    this.changed.emit();
  }

  public display(value: unknown): string {
    return typeof value === 'string' ? value : (JSON.stringify(value) ?? '');
  }

  public set(name: string, type: string, text: string): void {
    if (!this.editable) return;
    let value: unknown = text;
    if (type === 'array') {
      try {
        value = JSON.parse(text);
      } catch {
        /* Preserve incomplete text in the draft; validation blocks publication. */
      }
    }
    this.config.parameters[name] = value;
    this.changed.emit();
  }
}

import { ChangeDetectorRef, Component, DestroyRef, inject, Signal } from '@angular/core';
import { ActivatedRoute, NavigationEnd, ROUTER_OUTLET_DATA, Router } from '@angular/router';
import { AuthService } from '@runloom/studio-platform';
import type { HostedManagementSection } from '../../routing/workspace-paths';
import { RemoteOutlet } from '../remote-outlet/remote-outlet.component';

@Component({
  selector: 'runloom-workspace-page',
  imports: [RemoteOutlet],
  templateUrl: './workspace-page.component.html',
  styleUrl: './workspace-page.component.scss',
})
export class WorkspacePage {
  public readonly auth = inject(AuthService);
  public readonly layout = inject(ROUTER_OUTLET_DATA) as Signal<{ navigationExpanded: boolean }>;
  private readonly route = inject(ActivatedRoute);
  public readonly management = this.route.snapshot.data['application'] === 'management';
  public readonly platform = this.route.snapshot.data['application'] === 'platform';

  public get platformSection(): string {
    return this.route.snapshot.paramMap.get('section') || 'health';
  }
  public readonly projectsView = this.route.snapshot.data['view'] === 'projects';

  public get projectId(): string {
    return this.route.snapshot.paramMap.get('projectId') ?? '';
  }

  public get workflowId(): string {
    return this.route.snapshot.paramMap.get('workflowId') ?? '';
  }

  public get section(): HostedManagementSection {
    const route = this.route.snapshot;
    return (route.firstChild ?? route).data['section'] ?? 'teams';
  }

  public constructor() {
    const cd = inject(ChangeDetectorRef);
    const subscription = inject(Router).events.subscribe((event) => {
      if (event instanceof NavigationEnd) cd.markForCheck();
    });
    inject(DestroyRef).onDestroy(() => subscription.unsubscribe());
  }
}

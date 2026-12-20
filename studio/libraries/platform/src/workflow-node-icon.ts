import { ChangeDetectionStrategy, Component, Input } from '@angular/core';
import { workflowNodeAccent } from './workflow-node-colors';

@Component({
  selector: 'runloom-workflow-node-icon',
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './workflow-node-icon.html',
  styleUrl: './workflow-node-icon.scss',
  host: {
    'aria-hidden': 'true',
    '[style.--rl-node-accent]': 'accent(type)',
  },
})
export class WorkflowNodeIcon {
  @Input({ required: true }) public type?: string;
  protected readonly accent = workflowNodeAccent;
}

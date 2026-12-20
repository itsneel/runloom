import { Component, signal } from '@angular/core';

@Component({
  selector: 'runloom-run-expressions',
  templateUrl: './run-expressions.component.html',
  styleUrl: './run-expressions.component.scss',
})
export class RunExpressions {
  public readonly expressions = [
    { value: '${run.workflow_id}', description: 'Workflow ID of the current workflow.' },
    {
      value: '${run.root_workflow_id}',
      description: 'Workflow ID of the root workflow. All descendants share it.',
    },
    {
      value: '${run.run_id}',
      description: 'Temporal Run ID of this execution. Each child has its own.',
    },
  ];
  public readonly feedback = signal('');

  public async copy(value: string): Promise<void> {
    this.feedback.set('');
    try {
      await navigator.clipboard.writeText(value);
      this.feedback.set('Copied ' + value);
    } catch {
      this.feedback.set('Clipboard unavailable. Select the expression and copy it manually.');
    }
  }
}

import type { StepType, WorkflowStep } from '../../../core/models/workflow.types';
export interface PaletteItem {
  type: StepType;
  label: string;
  summary: string;
  operation?: 'slack-send';
}

export const workflowPalette: PaletteItem[] = [
  {
    type: 'integration',
    label: 'Integration',
    summary: 'Google Sheets, Gmail, Drive, Calendar, Slack, Teams, Outlook, Notion and HubSpot',
  },
  {
    type: 'integration',
    operation: 'slack-send',
    label: 'Slack',
    summary: 'Send a message to a Slack channel using a team connection',
  },
  {
    type: 'transform',
    label: 'Transform',
    summary: 'Map fields, apply defaults and convert types without code',
  },
  {
    type: 'collection',
    label: 'Collection',
    summary: 'Filter, sort, limit, deduplicate, split, compare, count or sum records',
  },
  { type: 'merge', label: 'Merge', summary: 'Append arrays or join records by matching fields' },
  { type: 'guard', label: 'Failure handler', summary: 'Run a recovery path if a step fails' },
  { type: 'repeat', label: 'Repeat until', summary: 'Repeat a path until its condition is true' },
  {
    type: 'foreach',
    label: 'For Each',
    summary: 'Process each item with bounded concurrency and collect results',
  },
  { type: 'fail', label: 'Fail workflow', summary: 'Stop with an explicit failure reason' },
  {
    type: 'file',
    label: 'File operation',
    summary: 'Read, write, list or delete files in connected storage',
  },
  {
    type: 'database',
    label: 'Database',
    summary: 'Query a database using a saved team connection',
  },
  { type: 'email', label: 'Email', summary: 'Send a message using configured SMTP' },
  { type: 'code', label: 'Custom Code', summary: 'Transform JSON with JavaScript' },
  { type: 'http', label: 'External API', summary: 'Call an HTTPS API using team secrets' },
  { type: 'end', label: 'End workflow', summary: 'Finish this workflow successfully now' },
  { type: 'activity', label: 'Action', summary: 'Do work in another system' },
  { type: 'llm', label: 'AI / LLM', summary: 'Generate or analyze with a model' },
  { type: 'decision', label: 'AI Decision', summary: 'Choose actions with AI, once or repeatedly' },
  {
    type: 'subworkflow',
    label: 'Subworkflow',
    summary: 'Call a published workflow and use its result',
  },
  { type: 'wait', label: 'Wait', summary: 'Continue automatically after time' },
  { type: 'callback', label: 'Callback', summary: 'Wait for data from a system' },
  {
    type: 'signal',
    label: 'Wait for Signal',
    summary: 'Hold this path until a named event arrives',
  },
  { type: 'approval', label: 'Approval', summary: 'Wait for a human decision' },
  { type: 'pause', label: 'Pause', summary: 'Stop until an operator resumes' },
  { type: 'condition', label: 'Decision', summary: 'Choose a path using data' },
  { type: 'parallel', label: 'Parallel', summary: 'Run independent paths together' },
];

export function stepLabel(step: WorkflowStep): string {
  if (step.integration?.operation === 'slack-send') return 'Slack';
  return workflowPalette.find((item) => item.type === step.type)?.label ?? step.type;
}

export function stepSummary(step: WorkflowStep): string {
  switch (step.type) {
    case 'integration':
      return step.integration?.operation || 'Choose a business integration';
    case 'transform':
      return `${step.data?.fields?.length ?? 0} mapped fields`;
    case 'collection':
    case 'merge':
      return step.data?.operation || 'Choose an operation';
    case 'guard':
      return 'Body and failure paths';
    case 'repeat':
      return `Up to ${step.repeat?.max_iterations ?? 1} attempts`;
    case 'foreach':
      return `${step.foreach?.concurrency ?? 1} concurrent items · up to 100 items`;
    case 'fail':
      return step.message || 'Set the failure reason';
    case 'email':
      return step.email?.subject || 'Set subject and recipients';
    case 'code':
      return 'JavaScript · JSON input → JSON output';
    case 'http':
      return `${step.http?.method || 'GET'} ${step.http?.url || 'Set API URL'}`;
    case 'file':
      return `${step.file?.operation || 'read'} · ${step.file?.connection_id || 'Choose a connection'}`;
    case 'database':
      return `${step.database?.operation || 'select'} · ${step.database?.connection_id || 'Choose a connection'}`;
    case 'end':
      return 'Workflow ends here — no following nodes run';
    case 'activity':
      return step.activity ?? 'Choose an action';
    case 'llm':
      return `${step.model || 'default'} · ${step.prompt || 'Add a prompt'}`;
    case 'decision':
      return `${step.decision?.mode === 'agent' ? 'Decide repeatedly' : step.decision?.mode === 'multiple' ? 'Choose several' : 'Choose one'} · ${step.branches?.length ?? 0} actions`;
    case 'subworkflow':
      return `${step.definition_id || 'Choose a workflow'} · ${step.version ? 'v' + step.version : 'Saved draft'}`;
    case 'wait':
      return `Continue automatically after ${step.seconds ?? 0} seconds`;
    case 'callback':
      return `Wait for “${step.callback_key ?? 'external.event'}”`;
    case 'signal':
      return `Wait for signal “${step.signal_name ?? 'event.ready'}”`;
    case 'approval':
      return step.prompt ?? 'Wait for approval';
    case 'pause':
      return step.message ?? 'Wait for an operator';
    case 'condition':
      return 'Route using a condition';
    case 'parallel':
      return `${step.branches?.length ?? 0} paths run together`;
  }
}

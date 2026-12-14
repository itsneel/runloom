import type { WorkflowDefinition } from '../../../core/models/workflow.types';
import guided from './guided-examples.json';

// Only the reviewed snapshot can publish a child. Never publish downloaded content.
export const parallelExampleInput = { customer: 'Avery', reviewer: 'Jordan' };

export function parallelExample(suffix: string): {
  child: WorkflowDefinition;
  parent: WorkflowDefinition;
} {
  const { root, children } = structuredClone(guided.parallel);
  const child = Object.values(children)[0] as WorkflowDefinition;
  const parent = root as WorkflowDefinition;
  child.id = `parallel-greeting-${suffix}`;
  child.version = 0;
  parent.id = `parallel-parent-${suffix}`;
  for (const branch of parent.steps[0].branches!) {
    branch.steps[0].definition_id = child.id;
    branch.steps[0].timeout_seconds = 60;
  }
  parent.steps.push({
    id: 'done',
    name: 'Return both greetings and end',
    type: 'end',
    message: 'Both children finished. Workflow will end now.',
    with: root.output,
  });
  return { child, parent };
}

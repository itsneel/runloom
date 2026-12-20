import type { RunRecord } from '../models/run.models';

export interface RunBranch {
  id: string;
  run?: RunRecord;
  children: RunBranch[];
}

// Tree pages accumulate. Keep just the display fields and relationship IDs,
// never previous pages' workflow inputs, outputs or node payloads.
export function mergeTreePage(previous: RunRecord[], page: RunRecord[]): RunRecord[] {
  const unique = new Map(previous.map((run) => [run.workflow_id, run]));
  for (const run of page) {
    const state = run.state;
    unique.set(run.workflow_id, {
      ...run,
      input: undefined,
      output: undefined,
      state: state && {
        status: state.status,
        parent_workflow_id: state.parent_workflow_id,
        child_workflows: state.child_workflows,
      },
    });
  }
  return Array.from(unique.values());
}

// A filtered-out parent or a parent on a later page is a navigation link,
// never a matching run. Use both sides of the relationship for older records.
export function runForest(runs: RunRecord[], includeChildLinks = false): RunBranch[] {
  const nodes = new Map<string, RunBranch>();
  const parents = new Map<string, string>();

  function node(id: string): RunBranch {
    let value = nodes.get(id);
    if (!value) {
      value = { id, children: [] };
      nodes.set(id, value);
    }
    return value;
  }
  for (const run of runs) {
    node(run.workflow_id).run = run;
    for (const id of Object.values(run.state?.child_workflows ?? {})) {
      if (id && id !== run.workflow_id) {
        parents.set(id, run.workflow_id);
        if (includeChildLinks) node(id);
      }
    }
  }
  for (const run of runs) {
    const id = run.workflow_id;
    const root = run.metadata?.root_execution_id;
    const parent = run.state?.parent_workflow_id || parents.get(id) || root;
    if (!parent || parent === id) continue;
    parents.set(id, parent);
    // Keep a missing intermediate parent under the recorded root when possible.
    if (!node(parent).run && root && root !== parent && root !== id && !parents.has(parent)) {
      parents.set(parent, root);
      node(root);
    }
  }
  const roots: RunBranch[] = [];
  for (const branch of nodes.values()) {
    const parent = parents.get(branch.id);
    if (parent && nodes.has(parent) && !wouldCycle(branch.id, parent, parents)) {
      nodes.get(parent)!.children.push(branch);
    } else {
      parents.delete(branch.id);
      roots.push(branch);
    }
  }
  return roots;
}

function wouldCycle(id: string, parent: string, parents: Map<string, string>): boolean {
  const seen = new Set([id]);
  let next: string | undefined = parent;
  while (next) {
    if (seen.has(next)) return true;
    seen.add(next);
    next = parents.get(next);
  }
  return false;
}

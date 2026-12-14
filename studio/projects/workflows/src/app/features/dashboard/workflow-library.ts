import type { WorkflowDefinition } from '../../core/models/workflow.types';
import { allDefinitionSteps } from '../builder/model/workflow-tree';

export interface LibraryItem {
  path: string;
  name: string;
  description: string;
  sha256: string;
  inputSha256?: string;
  modelCalls: number;
}
export type WorkflowExample = WorkflowSample | 'greeting' | 'review' | 'parallel-subworkflows';

export interface WorkflowSample {
  definition: WorkflowDefinition;
  input: Record<string, unknown>;
}
const source = 'https://raw.githubusercontent.com/itsneel/runloom-workflows/refs/heads/master/';
const digestPattern = /^[a-f0-9]{64}$/;
const pathPattern = /^[a-z][a-z0-9-]{0,63}\/[a-z][a-z0-9-]{0,63}$/;

async function download(path: string, limit: number) {
  const response = await fetch(source + path, {
    credentials: 'omit',
    referrerPolicy: 'no-referrer',
    redirect: 'error',
    cache: 'no-cache',
    signal: AbortSignal.timeout(15000),
  });
  if (!response.ok)
    throw new Error('Cannot load the public library. Retry or import a local release file.');
  const blob = await response.blob();
  if (blob.size > limit) throw new Error('Workflow library file exceeds the size limit.');
  return blob;
}

export const catalogRefreshMs = 5 * 60 * 1000;

export async function loadCatalog(): Promise<LibraryItem[]> {
  const catalog = await download('catalog.json', 2 * 1024 ** 2);
  const items = JSON.parse(await catalog.text());
  if (
    !Array.isArray(items) ||
    !items.every(
      (item) =>
        typeof item?.path === 'string' &&
        pathPattern.test(item.path) &&
        typeof item.name === 'string' &&
        item.name.trim() &&
        typeof item.sha256 === 'string' &&
        digestPattern.test(item.sha256) &&
        (item.inputSha256 === undefined ||
          (typeof item.inputSha256 === 'string' && digestPattern.test(item.inputSha256))),
    ) ||
    new Set(items.map((item) => item.path)).size !== items.length
  )
    throw new Error('Unexpected workflow catalogue format.');
  return items;
}

async function checkedFile(item: LibraryItem, file: string, expected: string, limit: number) {
  if (!pathPattern.test(item.path)) throw new Error('Invalid template path.');
  if (!crypto.subtle) throw new Error('Use HTTPS or import a downloaded release file.');
  const blob = await download(`${item.path}/${file}`, limit);
  const hash = await crypto.subtle.digest('SHA-256', await blob.arrayBuffer());
  const digest = Array.from(new Uint8Array(hash), (byte) =>
    byte.toString(16).padStart(2, '0'),
  ).join('');
  if (digest !== expected)
    throw new Error('This file differs from the catalogue. Reload the library and try again.');
  return blob;
}

export async function downloadTemplate(item: LibraryItem): Promise<File> {
  const file = await checkedFile(item, 'workflow.json', item.sha256, 3 * 1024 ** 2);
  return new File([file], 'workflow.json', { type: 'application/json' });
}

export async function downloadSample(item: LibraryItem): Promise<WorkflowSample> {
  if (!item.inputSha256)
    throw new Error('Test input is not indexed yet. Refresh examples or use Import release.');
  const [releaseFile, inputFile] = await Promise.all([
    downloadTemplate(item),
    checkedFile(item, 'sample-input.json', item.inputSha256, 256 * 1024),
  ]);
  const release = JSON.parse(await releaseFile.text());
  const input = JSON.parse(await inputFile.text());
  const root = release?.root;
  if (
    release?.format !== 'runloom.workflow-release/v1' ||
    release.source_team !== 'runloom-examples' ||
    !root ||
    root.schema_version !== '1.0' ||
    root.id !== item.path.split('/')[1] ||
    (root.kind !== undefined && root.kind !== 'main') ||
    typeof root.name !== 'string' ||
    !root.name.trim() ||
    !root.trigger ||
    !Array.isArray(root.steps) ||
    !root.steps.length ||
    !release.children ||
    typeof release.children !== 'object' ||
    Array.isArray(release.children) ||
    !Array.isArray(release.requirements) ||
    !input ||
    typeof input !== 'object' ||
    Array.isArray(input)
  )
    throw new Error('Invalid example release or test input.');
  const steps = allDefinitionSteps(root);
  if (
    Object.keys(release.children).length ||
    release.requirements.length ||
    steps.some((step) => step.type === 'subworkflow')
  )
    throw new Error(
      'This example needs dependency mapping. Ask a team administrator to use Import release.',
    );
  if (steps.some((step) => !step.id || !step.type)) throw new Error('Invalid workflow steps.');
  return { definition: { ...root, version: 0 }, input };
}

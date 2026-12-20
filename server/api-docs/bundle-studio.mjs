// Workflows and the docs site can prepare the contract offline, before installing npm tools.
import { readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve, sep } from 'node:path';

const studio = join(import.meta.dirname, 'studio');
const entry = join(studio, 'openapi.json');
const output = resolve(studio, '../../workflows/internal/api/studio.openapi.json');
const schemas = new Map([
  [resolve(studio, '../../../spec/workflow.schema.json'), 'WorkflowDefinition'],
  [resolve(studio, '../../../spec/schedule.schema.json'), 'ScheduleRequest'],
]);

function lookup(document, pointer, ref) {
  if (!pointer) return document;
  if (!pointer.startsWith('/')) throw new Error('Expected a JSON pointer in ' + ref);
  for (const part of pointer.slice(1).split('/')) {
    const key = part.replaceAll('~1', '/').replaceAll('~0', '~');
    if (document == null || !Object.hasOwn(document, key))
      throw new Error('Missing reference ' + ref);
    document = document[key];
  }
  return document;
}

export function bundleStudio() {
  const documents = new Map();
  const visiting = new Set();
  const internal = new Set();

  function load(file) {
    if (!documents.has(file)) {
      if ((!file.startsWith(studio + sep) || !file.endsWith('.json')) && !schemas.has(file))
        throw new Error('Unsupported Studio reference ' + file);
      const document = JSON.parse(readFileSync(file, 'utf8'));
      if (schemas.has(file)) {
        delete document.$id;
        delete document.$schema;
      }
      documents.set(file, document);
    }
    return documents.get(file);
  }

  // Inline only external fragments. Keep references back to the root as internal
  // pointers, including recursive references within the two embedded JSON schemas.
  function expand(value, file) {
    if (Array.isArray(value)) return value.map((item) => expand(item, file));
    if (!value || typeof value !== 'object') return value;
    const { $ref, ...siblings } = value;
    if ($ref === undefined)
      return Object.fromEntries(
        Object.entries(value).map(([key, item]) => [key, expand(item, file)]),
      );
    if (typeof $ref !== 'string' || !$ref || $ref.split('#').length > 2)
      throw new Error('Invalid Studio reference ' + $ref);
    const [path, pointer = ''] = $ref.split('#');
    const target = path ? resolve(dirname(file), path) : file;
    if (target === entry || (!path && schemas.has(file))) {
      const base = target === entry ? '#' : '#/components/schemas/' + schemas.get(file);
      internal.add(base + pointer);
      return { $ref: base + pointer, ...expand(siblings, file) };
    }
    const id = target + '#' + pointer;
    if (visiting.has(id)) throw new Error('Circular external reference ' + $ref);
    visiting.add(id);
    const fragment = lookup(load(target), pointer, $ref);
    const result = { ...expand(fragment, target), ...expand(siblings, file) };
    visiting.delete(id);
    return result;
  }

  const spec = expand(load(entry), entry);
  for (const ref of internal) lookup(spec, ref.slice(1), ref);
  return spec;
}

export function prepareStudio({ write = true } = {}) {
  const data = Buffer.from(JSON.stringify(bundleStudio(), null, 2) + '\n');
  if (!write) return data;
  try {
    if (data.equals(readFileSync(output))) return data;
  } catch (error) {
    if (error.code !== 'ENOENT') throw error;
  }
  // Parallel builds must never embed a partially written document.
  const tmp = output + '.' + process.pid;
  try {
    writeFileSync(tmp, data);
    renameSync(tmp, output);
    return data;
  } finally {
    rmSync(tmp, { force: true });
  }
}

if (import.meta.main) prepareStudio();

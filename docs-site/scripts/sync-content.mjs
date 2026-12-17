import fs from 'node:fs/promises';
import { existsSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createHash } from 'node:crypto';
import { Marked } from 'marked';

const project = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const root = await fs.realpath(process.env.RUNLOOM_DOCS_ROOT || path.resolve(project, '..'));
const check = process.argv.includes('--check');
const pages = JSON.parse(await fs.readFile(path.join(project, 'content/pages.json'), 'utf8'));
const manifest = {};
const target = path.join(project, 'content/snapshot.json');

// Native builds and Docker use the same reviewed list. A Markdown link alone must
// never be able to publish a local file, even through a symlink.
const rules = await fs.readFile(path.join(root, 'docs-site/Dockerfile.dockerignore'), 'utf8');
const approved = new Set(
  rules
    .split(/\r?\n/)
    .filter((line) => line.startsWith('!') && !line.startsWith('!docs-site/'))
    .map((line) => line.slice(1)),
);
const contracts = new Map([
  ['server/workflows/internal/api/studio.openapi.json', 'studio.json'],
  ['server/workflows/internal/api/consumer.openapi.json', 'consumer.json'],
  ['server/auth/internal/api/platform.openapi.json', 'platform.json'],
  ['spec/workflow.schema.json', 'workflow.schema.json'],
]);
const dirs = ['imported', 'sources', 'contracts'].map((dir) => path.join(project, 'content', dir));
// On a clean checkout, --check validates the inputs without writing anything.
// Once staging has started, a partial or stale result must fail verification.
const clean = check && ![target, ...dirs].some(existsSync);
if (!check) {
  for (const dir of dirs) await fs.rm(dir, { recursive: true, force: true });
  await fs.rm(target, { force: true });
}

async function copy(source, destination) {
  if (!approved.has(source)) throw new Error(`Unapproved documentation source: ${source}`);
  const resolved = await fs.realpath(path.join(root, source));
  const physical = path.relative(root, resolved);
  if (!approved.has(physical) || physical.startsWith('..'))
    throw new Error(`Unapproved documentation symlink: ${source}`);
  const data = await fs.readFile(resolved);
  manifest[source] = { destination, sha256: createHash('sha256').update(data).digest('hex') };
  const output = path.join(project, destination);
  if ((check && !clean) || destination === 'LICENSE') {
    if (!(await fs.readFile(output)).equals(data)) throw new Error(`Stale snapshot: ${source}`);
  } else if (!check) {
    await fs.mkdir(path.dirname(output), { recursive: true });
    await fs.writeFile(output, data);
  }
  return data.toString('utf8');
}
const markdown = new Marked();
const sources = new Set(pages.filter((p) => p.source).map((p) => p.source));
const attachments = new Set();
for (const source of sources) {
  const body = await copy(source, `content/imported/${path.basename(source)}`);
  markdown.walkTokens(markdown.lexer(body), (token) => {
    if (token.type !== 'link' || /^(?:[a-z]+:|#|\/)/i.test(token.href)) return;
    const target = path.posix.normalize(
      path.posix.join(path.posix.dirname(source), token.href.split('#')[0]),
    );
    if (approved.has(target) && !sources.has(target) && !contracts.has(target))
      attachments.add(target);
  });
}
for (const name of ['callback-requests', 'callback-upload-modes'])
  attachments.add(`docs/diagrams/${name}.svg`);
for (const source of attachments) await copy(source, `content/sources/${source}`);
// A contract also linked from a guide needs only one staged file. The renderer
// publishes both download URLs using this manifest.
for (const [source, name] of contracts) await copy(source, `content/contracts/${name}`);
await copy('LICENSE', 'LICENSE');
const encoded = JSON.stringify(manifest, null, 2) + '\n';
if (check) {
  if (!clean && (await fs.readFile(target, 'utf8')) !== encoded)
    throw new Error('Snapshot manifest is stale');
} else await fs.writeFile(target, encoded);
console.log(
  `${check ? 'Verified' : 'Imported'} ${Object.keys(manifest).length} public documentation inputs.`,
);

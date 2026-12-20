// Builds use the reviewed manifest. Explicit full sync discovers links and updates hashes.
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createHash } from 'node:crypto';

const project = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const root = path.resolve(project, '..');
const check = process.argv.includes('--check');
const prepare = process.argv.includes('--prepare');
const contractsOnly = process.argv.includes('--contracts-only');
const studio = 'server/workflows/internal/api/studio.openapi.json';
const contracts = new Map([
  [studio, 'studio.json'],
  ['server/workflows/internal/api/consumer.openapi.json', 'consumer.json'],
  ['server/auth/internal/api/platform.openapi.json', 'platform.json'],
  ['spec/workflow.schema.json', 'workflow.schema.json'],
]);
const snapshotPath = path.join(project, 'content/snapshot.json');
const manifest = {};

const digest = (data) => createHash('sha256').update(data).digest('hex');

// Go snippets and the license stay tracked. Everything else in the manifest is generated.
function generated(destination) {
  return destination.startsWith('content/') && !destination.endsWith('.go');
}

async function copy(source, destination) {
  // Standalone builds verify prepared files in syncInputs and never need the bundler.
  const data =
    source === studio
      ? (await import('../../server/api-docs/bundle-studio.mjs')).prepareStudio({ write: !check })
      : await fs.readFile(path.join(root, source));
  manifest[source] = { destination, sha256: digest(data) };
  const target = path.join(project, destination);
  if (check) {
    // A clean checkout has no generated files. The manifest still checks their hashes.
    if (!generated(destination) || (await fileExists(target))) {
      if (!(await fs.readFile(target)).equals(data)) throw new Error(`Stale snapshot: ${source}`);
    }
  } else {
    await fs.mkdir(path.dirname(target), { recursive: true });
    await fs.writeFile(target, data);
  }
  return data.toString('utf8');
}

async function fileExists(file) {
  return (await fs.stat(file, { throwIfNoEntry: false })) !== undefined;
}

async function syncInputs() {
  // A prepared standalone directory can be built without the repository.
  const standalone =
    (prepare || contractsOnly) &&
    !(await fileExists(path.join(root, 'server'))) &&
    !(await fileExists(path.join(root, 'spec')));
  const snapshot = (standalone || prepare) && JSON.parse(await fs.readFile(snapshotPath, 'utf8'));
  const inputs = new Map(
    [...contracts].map(([source, name]) => [source, 'content/contracts/' + name]),
  );
  if (prepare) {
    for (const [source, { destination }] of Object.entries(snapshot)) {
      if (!generated(destination) || contracts.has(source)) continue;
      if (
        path.isAbsolute(source) ||
        source.split('/').includes('..') ||
        (destination !== 'content/imported/' + path.basename(source) &&
          destination !== 'content/sources/' + source)
      )
        throw new Error('Invalid docs input: ' + source);
      inputs.set(source, destination);
    }
  }
  for (const [source, destination] of inputs) {
    if (standalone) {
      const target = path.join(project, destination);
      if (
        !(await fileExists(target)) ||
        digest(await fs.readFile(target)) !== snapshot[source]?.sha256
      )
        throw new Error(
          `Missing or stale ${destination}. Run make prepare-docs before building the image. If the source changed, run make sync-docs in a full checkout to refresh the recorded hashes.`,
        );
    } else {
      await copy(source, destination);
    }
  }
  return inputs.size;
}

if (prepare || contractsOnly) {
  const count = await syncInputs();
  console.log('Prepared ' + count + ' public docs inputs.');
} else {
  await syncAll();
}

async function syncAll() {
  const { Marked } = await import('marked');
  const pages = JSON.parse(await fs.readFile(path.join(project, 'content/pages.json'), 'utf8'));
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
      if (!target.startsWith('../') && !sources.has(target)) attachments.add(target);
    });
  }
  // Register the contract snapshots first so links in guides reuse their destinations.
  await syncInputs();
  for (const source of attachments) {
    if (Object.hasOwn(manifest, source)) continue;
    // Only explicitly linked public source documents; never credential or runtime files.
    if (
      !/\.(md|json|ya?ml|go|ts|mjs|txt)$/.test(source) ||
      /(?:^|\/)(?:secrets|data|var)\//.test(source) ||
      source === 'docs/rebranding.md'
    )
      continue;
    try {
      if ((await fs.stat(path.join(root, source))).isFile())
        await copy(source, `content/sources/${source}`);
    } catch (error) {
      if (error.code !== 'ENOENT') throw error;
    }
  }
  // Package only reviewed, self-contained diagrams in the public source snapshot.
  for (const name of ['callback-requests', 'callback-upload-modes', 'knowledge-base']) {
    const source = `docs/diagrams/${name}.svg`;
    await copy(source, `content/sources/${source}`);
  }
  await copy('LICENSE', 'LICENSE');
  const encoded = JSON.stringify(manifest, null, 2) + '\n';
  if (check) {
    if ((await fs.readFile(snapshotPath, 'utf8')) !== encoded)
      throw new Error('Snapshot manifest is stale');
  } else await fs.writeFile(snapshotPath, encoded);
  console.log(
    `${check ? 'Verified' : 'Imported'} ${Object.keys(manifest).length} public source snapshots.`,
  );
}

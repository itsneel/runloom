// Ordinary builds prepare only the four public contracts. Full sync also imports guides.
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createHash } from 'node:crypto';

const project = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const root = path.resolve(project, '..');
const check = process.argv.includes('--check');
const contractsOnly = process.argv.includes('--contracts-only');
const contracts = new Map([
  ['server/workflows/internal/api/studio.openapi.json', 'studio.json'],
  ['server/workflows/internal/api/consumer.openapi.json', 'consumer.json'],
  ['server/auth/internal/api/platform.openapi.json', 'platform.json'],
  ['spec/workflow.schema.json', 'workflow.schema.json'],
]);
const snapshotPath = path.join(project, 'content/snapshot.json');
const manifest = {};
const digest = (data) => createHash('sha256').update(data).digest('hex');
async function copy(source, destination) {
  const data = await fs.readFile(path.join(root, source));
  manifest[source] = { destination, sha256: digest(data) };
  const target = path.join(project, destination);
  if (check) {
    // A clean checkout has no generated contracts. The manifest still checks their hashes.
    if (contracts.has(source) && !(await fileExists(target))) return;
    if (!(await fs.readFile(target)).equals(data)) throw new Error(`Stale snapshot: ${source}`);
  } else {
    await fs.mkdir(path.dirname(target), { recursive: true });
    await fs.writeFile(target, data);
  }
  return data.toString('utf8');
}
async function fileExists(file) {
  return (await fs.stat(file, { throwIfNoEntry: false })) !== undefined;
}

async function syncContracts() {
  // A prepared standalone directory can be built without the repository.
  const standalone =
    contractsOnly &&
    !(await fileExists(path.join(root, 'server'))) &&
    !(await fileExists(path.join(root, 'spec')));
  const snapshot = standalone && JSON.parse(await fs.readFile(snapshotPath, 'utf8'));
  for (const [source, name] of contracts) {
    const destination = `content/contracts/${name}`;
    if (standalone) {
      const target = path.join(project, destination);
      if (
        !(await fileExists(target)) ||
        digest(await fs.readFile(target)) !== snapshot[source]?.sha256
      )
        throw new Error(
          `Missing or stale ${destination}. Run make sync-docs-contracts before building the image. If the source changed, run make sync-docs in a full checkout to refresh the recorded hashes.`,
        );
    } else {
      await copy(source, destination);
    }
  }
}

if (contractsOnly) {
  await syncContracts();
  console.log(`Prepared ${contracts.size} public contracts.`);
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
  await syncContracts();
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
  for (const name of ['callback-requests', 'callback-upload-modes']) {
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

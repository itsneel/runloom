import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import assert from 'node:assert/strict';
import SwaggerParser from '@apidevtools/swagger-parser';
import { prepareStudio } from './bundle-studio.mjs';
import { platformSpec } from './platform-spec.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const api = path.resolve(here, '../workflows/internal/api'),
  check = process.argv.includes('--check');
const studio = prepareStudio({ write: !check });
await SwaggerParser.validate(JSON.parse(studio), { resolve: { file: false, http: false } });
console.log('PASS studio OpenAPI validation');
// A data snapshot keeps combined-route tests independent of sibling source trees.
const authRoutesSource = await fs.readFile(
  path.resolve(here, '../auth/internal/api/gateway.go'),
  'utf8',
);
const authRoutes = [
  ...authRoutesSource.matchAll(
    /HandleFunc\(\s*"(GET|POST|PUT|PATCH|DELETE) \/api\/v1\/studio([^\"]*)"/g,
  ),
]
  .map((match) => match[1].toLowerCase() + ' ' + match[2])
  .sort();
const authRoutesPath = path.join(api, 'testdata/auth-studio-routes.json'),
  authRoutesJSON = JSON.stringify(authRoutes, null, 2) + '\n';
if (check)
  assert.equal(
    await fs.readFile(authRoutesPath, 'utf8'),
    authRoutesJSON,
    'Auth Studio route snapshot is stale',
  );
else {
  await fs.mkdir(path.dirname(authRoutesPath), { recursive: true });
  await fs.writeFile(authRoutesPath, authRoutesJSON);
}
const platformPath = path.resolve(here, '../auth/internal/api/platform.openapi.json');
const platformEncoded = JSON.stringify(platformSpec(), null, 2) + '\n';
if (check)
  assert.equal(
    await fs.readFile(platformPath, 'utf8'),
    platformEncoded,
    'Platform OpenAPI is stale',
  );
else await fs.writeFile(platformPath, platformEncoded);
await SwaggerParser.validate(platformPath);
const dist = path.join(here, 'node_modules/swagger-ui-dist');
for (const name of [
  'swagger-ui-bundle.js',
  'swagger-ui-bundle.js.LICENSE.txt',
  'swagger-ui.css',
  'LICENSE',
  'NOTICE',
]) {
  const source = await fs.readFile(path.join(dist, name));
  const target = path.join(api, 'docs', name);
  if (check)
    assert.deepEqual(await fs.readFile(target), source, `Vendored Swagger asset differs: ${name}`);
  else await fs.writeFile(target, source);
}
await SwaggerParser.validate(path.join(api, 'consumer.openapi.json'));
console.log('PASS consumer OpenAPI validation');
console.log(
  `PASS Swagger UI assets and tracked snapshots ${check ? 'match committed output' : 'generated'}`,
);

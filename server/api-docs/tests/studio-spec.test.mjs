import assert from 'node:assert/strict';
import test from 'node:test';
import { readFile } from 'node:fs/promises';
import { bundleStudio } from '../bundle-studio.mjs';

const workflow = JSON.parse(
  await readFile(new URL('../../../spec/workflow.schema.json', import.meta.url), 'utf8'),
);
const schedule = JSON.parse(
  await readFile(new URL('../../../spec/schedule.schema.json', import.meta.url), 'utf8'),
);
const spec = bundleStudio();

test('destination creation and updates share the optional webhook signing contract', () => {
  for (const operation of [
    spec.paths['/webhook-destinations'].post,
    spec.paths['/webhook-destinations/{id}'].put,
  ]) {
    const body = operation.requestBody.content['application/json'].schema;
    assert.equal(body.properties.signing.$ref, '#/components/schemas/WebhookSigning');
    assert(!body.required.includes('signing'));
  }
  const signing = spec.components.schemas.WebhookSigning;
  assert.deepEqual(signing.default, {
    content: 'id_timestamp_body',
    encoding: 'hex',
    header: 'Webhook-Signature',
    prefix: 'sha256=',
  });
  assert.deepEqual(signing.properties.content.enum, [
    'id_timestamp_body',
    'timestamp_body',
    'body',
  ]);
  assert.deepEqual(signing.properties.encoding.enum, ['hex', 'base64']);
});

test('generation retains draft-only workflow and empty-project deletion contracts', () => {
  for (const [path, id, extraStatus] of [
    ['/definitions/{id}', 'deleteDraftWorkflow', '423'],
    ['/projects/{project}', 'deleteEmptyProject', '409'],
  ]) {
    const operation = spec.paths[path].delete;
    assert.equal(operation.operationId, id);
    assert.equal(operation['x-required-role'], 'team editor/admin');
    for (const status of ['204', '401', '403', '404', '409', '503', extraStatus]) {
      assert(operation.responses[status], `${id}: missing ${status}`);
    }
    assert(
      operation.parameters.some(
        (p) => p.name === 'X-Runloom-Team' && p.in === 'header' && p.required,
      ),
    );
  }
  assert(spec.paths['/definitions/{id}'].get, 'Deletion must not replace existing reads');
  const editToken = spec.paths['/definitions/{id}'].delete.parameters.find(
    (parameter) => parameter.name === 'X-Runloom-Edit-Token',
  );
  assert.equal(editToken.required, false);
});

test('integration catalog includes action metadata and typed parameter mapping', () => {
  const catalog = spec.paths['/catalog'].get.responses['200'].content['application/json'].schema;
  const integrations = catalog.properties.integrations;
  assert.equal(integrations.type, 'array');
  assert.deepEqual(integrations.items.required, [
    'id',
    'provider',
    'name',
    'description',
    'parameters',
    'documentation',
    'mutates',
  ]);
  assert.equal(integrations.items.properties.mutates.type, 'boolean');
  assert.deepEqual(integrations.items.properties.parameters.items.properties.type.enum, [
    'string',
    'array',
  ]);
});

test('current workflow node schemas are carried into the generated Studio contract', () => {
  const schemas = spec.components.schemas;
  const canonical = JSON.parse(
    JSON.stringify(workflow).replaceAll(
      '#/$defs/',
      '#/components/schemas/WorkflowDefinition/$defs/',
    ),
  );
  assert.deepEqual(schemas.WorkflowDefinition.$defs, canonical.$defs);
  assert.deepEqual(
    Object.keys(schemas.DraftWorkflowDefinition.properties),
    Object.keys(workflow.properties),
  );
  assert.deepEqual(schemas.ScheduleRequest.properties, schedule.properties);
  for (const [name, property] of Object.entries(schedule.properties)) {
    assert.deepEqual(schemas.Schedule.properties[name], property);
  }
  for (const type of ['integration', 'transform', 'collection', 'merge', 'foreach', 'fail']) {
    assert(
      Object.values(workflow.$defs).some(
        (schema) =>
          schema.properties?.type?.const === type || schema.properties?.type?.enum?.includes(type),
      ),
      `Missing current node schema: ${type}`,
    );
  }
});

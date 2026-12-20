import assert from 'node:assert/strict';
import { setTimeout as delay } from 'node:timers/promises';

// Only the local smoke suite calls these helpers. Use its synthetic team and
// keep all credentials in memory. Assertion messages contain no payloads.
function controls(base, team, authorization) {
  const headers = {
    Authorization: authorization,
    'Content-Type': 'application/json',
    'X-Runloom-Team': team,
  };
  return async (path, method, body) => {
    const response = await fetch(base + '/api/v1/studio/mcp/access/' + path, {
      method,
      headers,
      body: JSON.stringify(body),
      signal: AbortSignal.timeout(15000),
    });
    assert.ok(response.ok, 'MCP control ' + method + ' returned ' + response.status);
    if (response.status !== 204) return response.json();
  };
}

async function connect(base, key) {
  let sequence = 0,
    protocol = '2025-11-25';

  const rpc = (method, params) =>
    fetch(base + '/api/v1/mcp', {
      method: 'POST',
      headers: {
        Authorization: 'Bearer ' + key,
        'Content-Type': 'application/json',
        Accept: 'application/json, text/event-stream',
        'MCP-Protocol-Version': protocol,
      },
      body: JSON.stringify({ jsonrpc: '2.0', id: ++sequence, method, params }),
      signal: AbortSignal.timeout(30000),
    });
  const response = await rpc('initialize', {
    protocolVersion: protocol,
    capabilities: {},
    clientInfo: { name: 'runloom-smoke', version: '1' },
  });
  assert.equal(response.status, 200);
  const handshake = await response.json();
  protocol = handshake.result.protocolVersion;
  assert.equal(handshake.result.serverInfo.name, 'runloom');
  return {
    rpc,
    async call(name, args, denied = false) {
      const response = await rpc('tools/call', { name, arguments: args });
      assert.equal(response.status, 200, name);
      const { result } = await response.json();
      assert.equal(Boolean(result?.isError), denied, name);
      if (!denied) return JSON.parse(result.content[0].text);
    },
  };
}

export async function verifyMcp(base, team, authorization) {
  const control = controls(base, team, authorization);
  await control('enabled', 'PUT', { enabled: true });
  try {
    const created = await control('connections', 'POST', {
      name: 'Service verification',
      days: 1,
      project: 'default',
      permissions: ['drafts:read', 'drafts:write', 'drafts:test', 'workflows:publish', 'runs:read'],
    });
    const client = await connect(base, created.token);
    assert.equal((await client.call('get_node_definition', { type: 'approval' })).type, 'approval');
    const draft = await client.call('create_draft', {
      project: 'default',
      definition: {
        schema_version: '1.0',
        name: 'MCP verification',
        steps: [{ id: 'finish', type: 'end' }],
      },
    });
    const workflow = draft.definition.id;
    const original = { workflow, revision: draft.revision };
    const edited = await client.call('update_node', {
      ...original,
      node_id: 'finish',
      node: { id: 'finish', type: 'end', name: 'Finish verification' },
    });
    assert.notEqual(edited.revision, original.revision);
    const saved = await client.call('get_draft', { workflow });
    assert.equal(saved.revision, edited.revision);
    assert.equal(saved.definition.steps[0].name, 'Finish verification');
    await client.call('publish_draft', original, true);
    const args = { workflow, revision: saved.revision };
    const run = await client.call('test_draft', args);
    assert.ok(run.workflow_id);
    const deadline = Date.now() + 60000;
    let status;
    do {
      status = (await client.call('get_run', { run: run.workflow_id })).temporal_status;
      if (status === 'completed') break;
      assert.ok(
        ['running', 'pending'].includes(status),
        'Unexpected MCP draft test status: ' + status,
      );
      await delay(500);
    } while (Date.now() < deadline);
    assert.equal(status, 'completed', 'Edited draft did not finish');
    await client.call('publish_draft', args);
    await control('connections/' + created.connection.id, 'DELETE');
    assert.equal((await client.rpc('tools/list', {})).status, 401);
  } finally {
    await control('enabled', 'PUT', { enabled: false });
  }
}

export async function verifyMachineMcp(base, team, authorization, clientId, machine, workflow) {
  const control = controls(base, team, authorization);
  const created = await control('connections', 'POST', {
    name: 'Machine verification',
    client: clientId,
    days: 1,
    project: 'default',
    permissions: ['workflows:read'],
  });
  assert.ok(!created.token);
  try {
    const response = await fetch(base + '/api/v1/mcp/token', {
      method: 'POST',
      headers: { Authorization: machine, 'Content-Type': 'application/json' },
      body: JSON.stringify({ connection: created.connection.id }),
      signal: AbortSignal.timeout(15000),
    });
    assert.equal(response.status, 200, 'Service-account MCP exchange');
    const token = await response.json();
    const client = await connect(base, token.access_token);
    const versions = await client.call('list_published', {});
    assert.deepEqual(
      versions.items.map((item) => [item.id, item.version]),
      [[workflow, 1]],
    );
    await client.call('get_draft', { workflow }, true);
  } finally {
    await control('connections/' + created.connection.id, 'DELETE');
  }
}

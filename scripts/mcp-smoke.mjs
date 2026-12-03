import assert from 'node:assert/strict';

// Run only inside the smoke suite's synthetic team. No token or run payload is logged.
export async function verifyMcp(base, team, authorization) {
  const headers = {
    Authorization: authorization,
    'Content-Type': 'application/json',
    'X-Runloom-Team': team,
  };
  const access = base + '/api/v1/studio/mcp/access/';
  async function control(path, method, body) {
    const response = await fetch(access + path, {
      method,
      headers,
      body: JSON.stringify(body),
      signal: AbortSignal.timeout(15000),
    });
    assert.ok(response.ok, 'MCP control ' + method + ' returned ' + response.status);
    if (response.status !== 204) return response.json();
  }
  await control('enabled', 'PUT', { enabled: true });
  let key,
    sequence = 0,
    protocol = '2025-11-25';
  async function rpc(method, params) {
    return fetch(base + '/api/v1/mcp', {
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
  }
  async function call(name, args) {
    const response = await rpc('tools/call', { name, arguments: args });
    assert.equal(response.status, 200, name);
    const { result } = await response.json();
    assert.ok(result && !result.isError, name + ' failed');
    return JSON.parse(result.content[0].text);
  }
  try {
    const created = await control('connections', 'POST', {
      name: 'Service verification',
      days: 1,
      project: 'default',
      permissions: ['drafts:read', 'drafts:write', 'drafts:test', 'workflows:publish', 'runs:read'],
    });
    key = created.token;
    const response = await rpc('initialize', {
      protocolVersion: protocol,
      capabilities: {},
      clientInfo: { name: 'runloom-smoke', version: '1' },
    });
    assert.equal(response.status, 200);
    const handshake = await response.json();
    protocol = handshake.result.protocolVersion;
    assert.equal(handshake.result.serverInfo.name, 'runloom');
    assert.equal((await call('get_node_definition', { type: 'approval' })).type, 'approval');
    const draft = await call('create_draft', {
      project: 'default',
      definition: {
        schema_version: '1.0',
        name: 'MCP verification',
        steps: [{ id: 'finish', type: 'end' }],
      },
    });
    const args = { workflow: draft.definition.id, revision: draft.revision };
    const run = await call('test_draft', args);
    assert.ok(run.workflow_id);
    await call('get_run', { run: run.workflow_id });
    await call('publish_draft', args);
    await control('connections/' + created.connection.id, 'DELETE');
    assert.equal((await rpc('tools/list', {})).status, 401);
  } finally {
    await control('enabled', 'PUT', { enabled: false });
  }
}

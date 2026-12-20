// Small self-contained examples for live authoring and browser fixtures.
// External systems are exercised only through validation, never by dispatching a request.
export const echo = (id = 'task') => ({
  id,
  type: 'activity',
  activity: 'runloom.echo',
  with: { value: '${input.value}' },
});

const branch = (id) => ({ id, steps: [echo(id.replace('_', '-') + '-step')] });
const pair = [branch('left'), branch('right')];
export const predicate = {
  left: '${input.value}',
  operator: 'equals',
  right: 2,
};
export const runtime = 'quickjs-ng-0.11.0-v1';
export const nodes = {
  activity: { activity: 'runloom.echo', with: { value: '${input.value}' } },
  approval: { prompt: 'Verify the invoice' },
  callback: { callback_key: 'invoice.ready', prompt: 'Await invoice' },
  code: {
    code: { runtime, source: 'return {value:input.value};' },
    with: { value: '${input.value}' },
  },
  collection: { data: { operation: 'count', source: '${input.items}' } },
  condition: {
    if: predicate,
    then: [echo('matched')],
    else: [echo('fallback')],
  },
  database: {
    database: {
      operation: 'sql',
      connection_id: 'reports',
      query: 'SELECT 1',
      limit: 5,
    },
  },
  decision: {
    prompt: 'Choose one route',
    model: 'default',
    decision: { mode: 'single' },
    branches: pair.map((b) => ({ ...b, description: 'Use ' + b.id })),
  },
  email: {
    email: {
      to: ['recipient@example.com'],
      subject: 'Invoice ready',
      text: 'Please review',
    },
  },
  end: { with: { status: 'complete' } },
  fail: { message: 'Invoice rejected' },
  file: {
    file: {
      operation: 'list',
      connection_id: 'reports',
      path: '.',
      allowed_extensions: ['.pdf'],
    },
  },
  foreach: {
    foreach: {
      items: '${input.items}',
      concurrency: 2,
      output: '${loop.item}',
    },
    branches: [branch('body')],
  },
  guard: { branches: [branch('body'), branch('on_error')] },
  http: { http: { url: 'https://example.com/orders', method: 'GET' } },
  integration: {
    integration: {
      operation: 'gmail-list',
      secret: 'mail-token',
      parameters: {},
    },
  },
  llm: { model: 'default', prompt: 'Summarize the request' },
  merge: {
    data: {
      operation: 'append',
      source: '${input.items}',
      other: '${input.extra}',
    },
  },
  parallel: { branches: pair },
  pause: { message: 'Confirm release' },
  repeat: {
    repeat: {
      until: { left: '${loop.index}', operator: 'equals', right: 1 },
      max_iterations: 3,
      wait_seconds: 1,
    },
    branches: [branch('body')],
  },
  signal: { signal_name: 'invoice.approved', prompt: 'Wait for review' },
  subworkflow: { definition_id: 'unavailable-child', version: 1, with: {} },
  transform: {
    data: {
      operation: 'map',
      source: '${input.items}',
      fields: [{ name: 'result', value: '${item.value}' }],
    },
  },
  wait: { seconds: 2 },
};

export const node = (type) => structuredClone({ id: 'task', type, ...nodes[type] });

export const draft = (...steps) => ({
  schema_version: '1.0',
  id: 'invoice-check',
  name: 'Invoice check',
  trigger: { type: 'manual' },
  version: 0,
  input_schema: { type: 'object' },
  steps,
});

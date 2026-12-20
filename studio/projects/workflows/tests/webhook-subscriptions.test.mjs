import test from 'node:test';
import assert from 'node:assert/strict';
import { loadTypeScript } from './helpers/load-typescript.mjs';

test('webhooks respect edit locks, isolate cancelled changes and validate custom JSON', async () => {
  let approve = false;

  const decorator = () => () => {};
  const { WebhookSubscriptions } = loadTypeScript(
    new URL(
      '../src/app/features/builder/components/webhooks/subscriptions.component.ts',
      import.meta.url,
    ),
    {
      modules: {
        '@angular/core': {
          Component: decorator,
          Input: decorator,
          Output: decorator,
          ViewChild: decorator,
          EventEmitter: class {
            count = 0;

            emit() {
              this.count++;
            }
          },
          inject: () => ({}),
          signal: (v) => Object.assign(() => v, { set: (x) => (v = x) }),
        },
        '@angular/forms': {},
        '@angular/common/http': {},
        rxjs: {},
        '@runloom/studio-platform': { injectDialogs: () => ({ confirm: async () => approve }) },
        '../../model/workflow-tree': {},
      },
    },
  );
  const c = new WebhookSubscriptions();
  c.definition = { id: 'invoice' };
  c.catalog.set({ items: [{ id: 'orders' }], events: ['run.completed'] });
  c.edit();
  assert.equal(c.draft.include_draft_runs, false);
  c.draft.include_draft_runs = true;
  c.save(c.draft);
  assert.equal(c.definition.webhooks, undefined);
  c.editable = true;
  c.draft.payload = { mode: 'custom' };
  c.body = '[]';
  c.save(c.draft);
  assert.equal(c.changed.count, 0);
  c.body = '{"status":"done"}';
  c.save(c.draft);
  assert.equal(c.changed.count, 1);
  c.edit(c.definition.webhooks[0]);
  assert.equal(c.draft.include_draft_runs, true);
  c.draft.include_draft_runs = false;
  assert.equal(c.definition.webhooks[0].include_draft_runs, true);
  c.draft.events.length = 0;
  assert.ok(c.definition.webhooks[0].events.length);
  await c.remove(0);
  assert.equal(c.definition.webhooks.length, 1);
  approve = true;
  const pending = c.remove(0);
  c.editable = false;
  await pending;
  assert.equal(c.definition.webhooks.length, 1);
  c.editable = true;
  await c.remove(0);
  assert.equal(c.definition.webhooks.length, 0);
  assert.equal(c.changed.count, 2);
});

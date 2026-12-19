import test from 'node:test';
import assert from 'node:assert/strict';
import {
  assignments,
  groupKey,
  reviewStats,
  validName,
} from '../src/app/features/review-groups/review-roster.ts';

test('review group name and ID preview match server limits', () => {
  for (const value of ['', ' ', '---', 'a+b', 'a_b', 'a.b', 'a/b', 'a\tb', '12345678901234567']) {
    assert.equal(validName(value), false, value);
  }
  for (const value of ['A', '0', '2026 Claims-A123', 'Tax - Research']) {
    assert.equal(validName(value), true, value);
  }
  assert.equal(groupKey('Tax - Research'), 'tax-research');
  assert.equal(groupKey('2026 Claims-A123'), 'g-2026-claims-a123');
});

test('editing preserves all assigned IDs in primary order', () => {
  assert.deepEqual(assignments({ group: 'a', additional_groups: ['b', 'c'] }), ['a', 'b', 'c']);
  assert.deepEqual(assignments({ group: 'a' }), ['a']);
});

test('count team roles once while preserving every assignment and empty or archived groups', () => {
  const groups = ['alpha', 'beta', 'legacy', 'empty'].map((id) => ({
    id,
    name: id,
    archived: id === 'legacy',
  }));
  const summary = reviewStats({
    groups,
    studio_roles: {},
    members: [
      {
        email: 'one@example.test',
        group: 'alpha',
        role: 'reviewer',
        additional_groups: ['beta', 'legacy'],
      },
      {
        email: 'two@example.test',
        group: 'beta',
        role: 'review_manager',
        additional_groups: ['alpha'],
      },
      { email: 'three@example.test', group: 'alpha', role: 'reviewer' },
    ],
  });
  assert.equal(summary.reviewers, 2);
  assert.equal(summary.managers, 1);
  assert.deepEqual(
    summary.groups.map((g) => [g.id, g.reviewers, g.managers]),
    [
      ['alpha', 2, 1],
      ['beta', 1, 1],
      ['legacy', 1, 0],
      ['empty', 0, 0],
    ],
  );
});

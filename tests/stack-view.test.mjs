import test from 'node:test';
import assert from 'node:assert/strict';
import { studioStacks } from '../cmd/alcove/web/stack-view.js';

test('Docker Studio yığınları yalnız gerçek projeleri gösterir, kayıp mağaza bağını gizler', () => {
  const stacks = [
    { name: 'managed', managed: true },
    { name: 'external', managed: false, external_compose_path: '/opt/stacks/a/compose.yaml', total: 1 },
    { name: 'external-no-path', managed: false, total: 2 },
    { name: 'arcane', managed: false, total: 0, install: { external: true, status: 'missing' } },
    { name: 'filebrowser', managed: false, external_compose_path: '  ', total: 0, install: { external: true, status: 'missing' } },
  ];
  assert.deepEqual(studioStacks(stacks).map((s) => s.name), ['managed', 'external', 'external-no-path']);
  assert.deepEqual(studioStacks(null), []);
  assert.deepEqual(studioStacks(undefined), []);
});

// node --test tests/icons.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { icon } from '../cmd/alcove/web/icons.js';

test('all literal icon names used by the web UI resolve to a real SVG', () => {
  const dir = path.join(path.dirname(fileURLToPath(import.meta.url)), '../cmd/alcove/web');
  const names = new Set();
  for (const file of fs.readdirSync(dir).filter((f) => f.endsWith('.js'))) {
    const source = fs.readFileSync(path.join(dir, file), 'utf8');
    for (const match of source.matchAll(/\bicon\(['"]([a-zA-Z0-9_-]+)['"]/g)) names.add(match[1]);
    for (const match of source.matchAll(/\bicon:\s*['"]([a-zA-Z0-9_-]+)['"]/g)) names.add(match[1]);
  }
  const fallback = icon('__missing_icon__');
  const missing = [...names].filter((name) => name !== 'box' && icon(name) === fallback).sort();
  assert.deepEqual(missing, []);
});

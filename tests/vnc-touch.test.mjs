import test from 'node:test';
import assert from 'node:assert/strict';
import { charToX11Keysym, sendUnicodeText } from '../cmd/alcove/web/vnc-touch.js';

test('charToX11Keysym maps ASCII, Latin-1 and Turkish Unicode characters properly', () => {
  assert.equal(charToX11Keysym('A'), 0x41);
  assert.equal(charToX11Keysym(' '), 0x20);
  assert.equal(charToX11Keysym('\n'), 0xFF0D);
  assert.equal(charToX11Keysym('\t'), 0xFF09);
  assert.equal(charToX11Keysym('\b'), 0xFF08);

  // Latin-1 Turkish letters map directly to their codepoint
  assert.equal(charToX11Keysym('ç'), 0x00E7);
  assert.equal(charToX11Keysym('ö'), 0x00F6);
  assert.equal(charToX11Keysym('ü'), 0x00FC);
  assert.equal(charToX11Keysym('Ç'), 0x00C7);
  assert.equal(charToX11Keysym('Ö'), 0x00D6);
  assert.equal(charToX11Keysym('Ü'), 0x00DC);

  // Extended Unicode Turkish letters require X11 Unicode keysym prefix 0x01000000
  assert.equal(charToX11Keysym('ğ'), 0x0100011F);
  assert.equal(charToX11Keysym('Ğ'), 0x0100011E);
  assert.equal(charToX11Keysym('ş'), 0x0100015F);
  assert.equal(charToX11Keysym('Ş'), 0x0100015E);
  assert.equal(charToX11Keysym('ı'), 0x01000131);
  assert.equal(charToX11Keysym('İ'), 0x01000130);
});

test('sendUnicodeText sends each codepoint with empty scancode so QEMU does not override Turkish chars', () => {
  const sent = [];
  sendUnicodeText((ks, code) => sent.push([ks, code]), 'ağş\n');
  assert.deepEqual(sent, [
    [0x61, ''],
    [0x0100011F, ''],
    [0x0100015F, ''],
    [0xFF0D, ''],
  ]);
});

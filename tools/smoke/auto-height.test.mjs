// Run with Node 24: node --test tools/smoke/auto-height.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { watchTextWidth } from '../../frontend/src/components/chat/autoHeight.ts';

test('rewrapping a draft waits until resize delivery has finished', (t) => {
  // A synchronous height write resizes both the observed box and the thread.
  const box = { parentElement: {}, scrollHeight: 30, style: { height: '30px' } };
  const frames = new Map();
  let id = 0, resize, disconnected = false;
  globalThis.ResizeObserver = class {
    constructor(callback) { resize = (width) => callback([{ contentRect: { width } }]); }
    observe(target) { assert.equal(target, box.parentElement); }
    disconnect() { disconnected = true; }
  };
  globalThis.requestAnimationFrame = (callback) => {
    frames.set(id, callback);
    return id++;
  };
  globalThis.cancelAnimationFrame = (key) => frames.delete(key);
  t.after(() => {
    delete globalThis.ResizeObserver;
    delete globalThis.requestAnimationFrame;
    delete globalThis.cancelAnimationFrame;
  });
  const nextFrame = () => {
    assert.equal(frames.size, 1);
    const [callback] = frames.values();
    frames.clear();
    callback();
  };

  const stop = watchTextWidth(box, 260);
  resize(518);
  box.scrollHeight = 52;
  resize(278);
  assert.equal(box.style.height, '30px');
  nextFrame();
  assert.equal(box.style.height, '52px');
  resize(278); // The height change alone does not ask for another measurement.
  assert.equal(frames.size, 0);

  resize(160);
  box.scrollHeight = 340;
  nextFrame();
  assert.equal(box.style.height, '260px');
  resize(518);
  stop();
  assert.equal(disconnected, true);
  assert.equal(frames.size, 0);
});

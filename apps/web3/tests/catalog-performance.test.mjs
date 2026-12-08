import test from 'node:test';
import assert from 'node:assert/strict';
import {itemGridWindow, ITEM_TILE_HEIGHT} from '../src/editor/virtualRows.ts';

test('38,235 items mount only visible rows and a small overscan buffer', () => {
  const count = 38235;
  for (const scrollTop of [0, 500, 80000, 180000]) {
    const w = itemGridWindow(count, 900, 700, scrollTop);
    assert.ok(w.end - w.start <= w.columns * (Math.ceil(700 / w.stride) + 7));
    assert.ok(w.start >= 0 && w.end <= count);
    assert.ok(w.offset <= scrollTop || w.end === count);
    assert.ok(w.offset + Math.ceil((w.end - w.start) / w.columns) * w.stride >= Math.min(scrollTop + 700, w.totalHeight));
  }
});

test('the last partial row is reachable, resizing changes columns, and empty lists have zero height', () => {
  const first = itemGridWindow(38235, 900, 500, 0);
  const last = itemGridWindow(38235, 900, 500, first.totalHeight - 500);
  assert.equal(last.end, 38235);
  assert.ok(last.start > 38000);
  assert.ok(itemGridWindow(38235, 400, 500, 0).columns < first.columns);
  assert.equal(itemGridWindow(0, 0, 500, 0).totalHeight, 0);
  assert.equal(itemGridWindow(1, 900, 500, 0).totalHeight, ITEM_TILE_HEIGHT);
});

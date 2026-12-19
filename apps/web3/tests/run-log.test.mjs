import test from 'node:test';
import assert from 'node:assert/strict';
import {filterRunLog, mergeRunLog, replayRunLog, runSessionNotice, runSessionStatusText} from '../src/dock/runLog.ts';

const line = seq => ({seq, text: `line ${seq}`, level: 'INFO'});

test('replay follows the explicit watermark even when the first page is short', async () => {
  const calls = [], collected = new Map(), gaps = [];
  const cursor = await replayRunLog(0, async (since, limit) => {
    calls.push([since, limit]);
    return since === 0
      ? {lines: [line(2), line(3)], replayGap: true, earliestSeq: 2, nextSeq: 3, throughSeq: 5}
      : {lines: [line(4), line(5)], replayGap: false, earliestSeq: 4, nextSeq: 5, throughSeq: 5};
  }, batch => mergeRunLog(collected, batch), gap => gaps.push(gap), () => true);
  assert.deepEqual(calls, [[0, 2000], [3, 2000]]);
  assert.equal(cursor, 5);
  assert.deepEqual([...collected.keys()], [2, 3, 4, 5]);
  assert.equal(gaps.length, 1);
  assert.equal(gaps[0].earliestSeq, 2);
});

test('tail truncation is reported instead of being treated as complete history', async () => {
  const collected = new Map(), gaps = [];
  const cursor = await replayRunLog(0, async () => ({
    lines: [line(4001), line(4002)], replayGap: true,
    earliestSeq: 4001, nextSeq: 4002, throughSeq: 4002,
  }), batch => mergeRunLog(collected, batch), gap => gaps.push(gap), () => true);
  assert.equal(cursor, 4002);
  assert.equal(collected.size, 2);
  assert.equal(gaps.length, 1);
});

test('legacy lines-only response remains readable but never proves history complete', async () => {
  const gaps = [], collected = new Map();
  const cursor = await replayRunLog(8, async () => ({lines: [line(9)]}),
    batch => mergeRunLog(collected, batch), gap => gaps.push(gap), () => true);
  assert.equal(cursor, 9);
  assert.equal(collected.get(9).text, 'line 9');
  assert.equal(gaps.length, 1);
});

test('live output received before history stays present and duplicates merge once', () => {
  const collected = new Map();
  mergeRunLog(collected, [line(6000)]);
  const result = mergeRunLog(collected, Array.from({length: 5005}, (_, index) => line(index + 1)));
  assert.equal(result.length, 5006); assert.equal(result[0].seq, 1); assert.equal(result.at(-1).text, 'line 6000');
  assert.equal(mergeRunLog(collected, [line(1)]), null);
});

test('late response after switching sessions never publishes', async () => {
  let current = true, publications = 0;
  const cursor = await replayRunLog(7, async () => { current = false; return {lines: [line(8)], nextSeq: 8, throughSeq: 8, replayGap: false}; },
    () => publications++, () => {}, () => current);
  assert.equal(cursor, 7); assert.equal(publications, 0);
});

test('read errors and non-advancing watermarks are rejected without spinning', async () => {
  await assert.rejects(replayRunLog(0, async () => { throw new Error('offline'); }, () => {}, () => {}, () => true), /offline/);
  let reads = 0, gaps = 0;
  const cursor = await replayRunLog(5, async () => { reads++; return {lines: [], replayGap: true, earliestSeq: 9, throughSeq: 9}; },
    () => {}, () => gaps++, () => true);
  assert.equal(cursor, 9); assert.equal(reads, 1); assert.equal(gaps, 1);
});

test('all levels including unknown and RAW are on by default; search combines with exclusions', () => {
  const mixed = [{level: 'error', text: '中文 NEEDLE 冲突'}, {level: 'DEBUG', text: 'needle debug'},
    {level: '', text: 'raw output'}, {level: 'CUSTOM', text: 'custom output'}];
  assert.equal(filterRunLog(mixed, new Set(), '').length, 4);
  assert.deepEqual(filterRunLog(mixed, new Set(['ERROR']), ' NeEdLe '), [mixed[1]]);
  assert.deepEqual(filterRunLog(mixed, new Set(['RAW']), 'output'), [mixed[3]]);
  assert.equal(filterRunLog(mixed, new Set(), '冲突')[0], mixed[0]);
});

test('lost and truncated replay have explicit user-facing notices', () => {
  assert.equal(runSessionStatusText('lost'), '运行状态未知');
  assert.equal(runSessionStatusText('exited', true), '已强制结束');
  assert.equal(runSessionStatusText('exited'), '已结束');
  assert.equal(runSessionStatusText('failed', true), '异常结束');
  assert.equal(runSessionNotice('lost', true), '运行状态未知，服务已失去对该进程的观察；部分较早日志无法读取');
  assert.equal(runSessionNotice('running', false), null);
});

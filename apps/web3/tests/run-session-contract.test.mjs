import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';

const entry = new URL('../src/api/launcher.ts', import.meta.url).pathname.replace(/^\/(\w:)/, '$1');
const compiled = await build({entryPoints: [entry], bundle: true, write: false, platform: 'node', format: 'esm'});
const api = await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);

const line = seq => ({seq, at: seq, stream: 'stdout', level: 'INFO', text: `line ${seq}`});

test('run-session replay schema preserves metadata and accepts legacy lines-only responses', () => {
  const legacy = api.runSessionLogSchema.parse({lines: [line(1)]});
  assert.equal(legacy.lines[0].seq, 1);
  assert.equal(legacy.replayGap, undefined);
  const replay = api.runSessionLogSchema.parse({lines: [line(7)], replayGap: true,
    earliestSeq: 7, nextSeq: 7, throughSeq: 9});
  assert.equal(replay.replayGap, true);
  assert.equal(replay.earliestSeq, 7);
  assert.equal(replay.nextSeq, 7);
  assert.equal(replay.throughSeq, 9);
});

test('SSE subscription carries the cursor and ignores duplicate replay after reconnect', () => {
  const oldEventSource = globalThis.EventSource;
  const received = [], gaps = [], sources = [];
  class FakeEventSource {
    constructor(url) { this.url = url; this.listeners = new Map(); this.closed = false; sources.push(this); }
    addEventListener(name, callback) { this.listeners.set(name, callback); }
    emit(name, data) { this.listeners.get(name)?.({data: JSON.stringify(data)}); }
    close() { this.closed = true; }
  }
  globalThis.EventSource = FakeEventSource;
  try {
    const close = api.subscribeRunSession('run /1', line => received.push(line.seq), undefined,
      {since: 4, onReplayGap: gap => gaps.push(gap)});
    assert.match(sources[0].url, /since=4/);
    sources[0].emit('line', line(5));
    sources[0].emit('line', line(5)); // Last-Event-ID reconnect can replay the boundary event.
    sources[0].emit('replay-gap', {earliestSeq: 7, throughSeq: 9});
    assert.deepEqual(received, [5]);
    assert.deepEqual(gaps, [{earliestSeq: 7, throughSeq: 9}]);
    close(); assert.equal(sources[0].closed, true);
  } finally {
    globalThis.EventSource = oldEventSource;
  }
});

test('run target accepts the bound source and the startup profile returned by Go', () => {
  const target = api.runTargetSchema.parse({
    minecraftDir: 'D:/fixture/instance', source: 'bound',
    mcVersion: '1.21.1', loader: 'neoforge', loaderVersion: '21.1.247',
    launcherReady: true, installedVersionId: 'neoforge-21.1.247',
  });
  assert.equal(target.source, 'bound');
  assert.equal(target.installedVersionId, 'neoforge-21.1.247');
});

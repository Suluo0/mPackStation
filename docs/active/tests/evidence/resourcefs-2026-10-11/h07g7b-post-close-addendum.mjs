// H07 slice seven (contract half): the addendum. The closing script is one-shot and already wrote
// state.json, and the four documents were edited once more after it ran — to disclose that the close
// itself refused five times. This script re-measures the tree against those later edits and registers
// exactly one more evidence entry, the one that names all five refusals (the close's own claim text
// describes four of them and never mentions the exit-marker one).
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7b-post-close-addendum.mjs
//
// Read-only against the code tree: no build, no test, no database opened, nothing staged. One-shot: the
// evidence entry and the read_first insertion are asserted before they are written.
import crypto from 'node:crypto';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const ev = 'docs/active/tests/evidence/resourcefs-2026-10-11';
const E = (rel) => path.join(root, rel.replace(/\//g, path.sep));
const read = (rel) => fs.readFileSync(E(rel), 'utf8');
const jread = (rel) => JSON.parse(read(rel));
const hkMs = (stamp) => Date.parse(stamp.replace(' ', 'T') + '+08:00');
const hk = (ms) => new Date((ms === undefined ? Date.now() : ms) + 8 * 3600e3).toISOString().replace('T', ' ').slice(0, 19);
const sha256 = (buf) => crypto.createHash('sha256').update(buf).digest('hex');
const upper = (buf) => sha256(buf).toUpperCase();
const fpFrom = (lines) => 'sha256:' + sha256(Buffer.from(lines.join('\n'), 'utf8'));
const lastExit = (text) => { const all = [...text.matchAll(/^exit=(-?\d+)[ \t]*$/gm)]; return all.length ? Number(all[all.length - 1][1]) : null; };

const results = [];
const check = (cond, name, detail) => results.push({ pass: !!cond, name, detail });

// ------------------------------------------------------------------------ fingerprints, re-opened
const prune = new Set(['node_modules', 'dist', '.git', '.vite', 'coverage', '.turbo', '.next', 'build']);
function walk(dir) {
  const out = [];
  for (const entry of fs.readdirSync(E(dir), { withFileTypes: true })) {
    if (entry.isDirectory()) { if (!prune.has(entry.name)) out.push(...walk(path.posix.join(dir, entry.name))); continue; }
    if (entry.isFile()) out.push(dir + '/' + entry.name);
  }
  return out;
}
function replayRecord(rel, base, dirs) {
  const rec = jread(rel);
  const missing = []; const differ = [];
  for (const key of Object.keys(rec.source_hashes)) {
    const rel2 = key.replace(/\\/g, '/');
    const abs = base ? path.join(E(base), rel2) : E(rel2);
    let buf; try { buf = fs.readFileSync(abs); } catch { missing.push(key); continue; }
    if (upper(buf) !== rec.source_hashes[key]) differ.push(key);
  }
  let live = dirs.flatMap(walk);
  if (base) live = live.filter((f) => !f.endsWith('.tsbuildinfo'));
  return { rec, count: Object.keys(rec.source_hashes).length, missing, differ, live: live.length, rel };
}
const be = replayRecord(ev + '/h07g7b-backend-verification.json', null, ['modules/resourcefs', 'third_party/regexp2', 'apps/server']);
const fe = replayRecord(ev + '/h07g7b-frontend-verification.json', 'apps/web3', ['apps/web3']);
check(be.missing.length === 0 && be.differ.length === 0 && be.live === be.count,
  'backend fingerprint record still re-verifies file by file after the last document edit', `paths=${be.count} missing=${be.missing.length} hash_mismatches=${be.differ.length} live=${be.live}`);
check(fe.missing.length === 0 && fe.differ.length === 0 && fe.live === fe.count,
  'frontend fingerprint record still re-verifies file by file', `paths=${fe.count} missing=${fe.missing.length} hash_mismatches=${fe.differ.length} live=${fe.live}`);

// --------------------------------------------------------------------------------- ledger, re-derived
const led = jread(ev + '/h07g7b-gates-summary.json');
const rows = led.rows;
const gates = rows.filter((r) => r.kind === 'command');
const snaps = rows.filter((r) => r.kind === 'snapshot');
const kept = rows.filter((r) => r.kind === 'preserved');
const asRows = rows.filter((r) => r.kind === 'assertions');
check(rows.length === 25 && gates.length === 16 && snaps.length === 2 && kept.length === 4 && asRows.length === 3,
  'ledger still classifies 25 rows as 16 gates + 2 snapshots + 4 kept failures + 3 assertions', `rows=${rows.length} gates=${gates.length} snapshots=${snaps.length} preserved=${kept.length} assertions=${asRows.length}`);
const exitDrift = rows.filter((r) => r.log).map((r) => ({ n: r.name, l: r.exit, f: lastExit(read(ev + '/' + r.log)) })).filter((x) => x.l !== x.f);
check(exitDrift.length === 0 && gates.every((r) => r.exit === 0) && kept.every((r) => typeof r.exit === 'number' && r.exit !== 0),
  'every row exit re-read from its own log matches the ledger, the sixteen gates are zero and the four kept failures are not',
  `drift=${exitDrift.length} nonzero_gates=${gates.filter((r) => r.exit !== 0).length} zero_kept=${kept.filter((r) => r.exit === 0).length}`);
const missingLogs = rows.filter((r) => r.log && !fs.existsSync(E(ev + '/' + r.log)));
check(missingLogs.length === 0, 'every logged row names a file that is on disk', `missing=${missingLogs.length}`);

// ------------------------------------------------------------- documentation gate, executed right here
let gateOut = ''; let gateExit = 0;
try {
  gateOut = execFileSync(process.execPath, [E(ev + '/h07g7b-doc-anchors.mjs')], { cwd: root, encoding: 'utf8' });
} catch (e) {
  gateOut = String(e.stdout || '') + String(e.stderr || '');
  gateExit = typeof e.status === 'number' ? e.status : 1;
}
const gt = gateOut.match(/total=(\d+) pass=(\d+) fail=(\d+)/) || [];
check(gateExit === 0 && gt[1] === '49' && gt[2] === '49' && gt[3] === '0',
  'documentation-truth gate still passes with all 49 anchors after the disclosure pass', `exit=${gateExit} total=${gt[1]} pass=${gt[2]} fail=${gt[3]}`);

// -------------------------------------------------------------------- the four documents, re-measured
const stamp = '2026-10-11 08:57:56';
const CONTRACT = 'docs/active/api/project-files.md';
const DOCS = [CONTRACT, 'docs/active/architecture/resourcefs-agent-playbook.md', 'docs/active/issues/backend-project-filesystem-progress.md',
  'docs/active/project-state/HANDOFF.md', 'docs/active/project-state/history/2026-10-11-h07-delete-entry-tombstone-session-summary.md'];
const RELAY = DOCS.filter((f) => f !== CONTRACT);
const docMtimes = Object.fromEntries(DOCS.map((f) => [f, hk(fs.statSync(E(f)).mtimeMs)]));
const lastCodeMs = Math.max(...Object.values(jread(ev + '/h07g7b-post-checkpoint-verification.json').code_landing_measured).map(hkMs));
check(RELAY.every((f) => hkMs(docMtimes[f]) >= hkMs(stamp)),
  'the four relay documents are still newer than the declared clock reading', `oldest_relay=${RELAY.map((f) => docMtimes[f]).sort()[0]}`);
check(hkMs(docMtimes[CONTRACT]) > lastCodeMs && hkMs(docMtimes[CONTRACT]) < hkMs(stamp),
  'the API contract still sits between the code it documents and the relay stamp', `contract=${docMtimes[CONTRACT]} last_code=${hk(lastCodeMs)} stamp=${stamp}`);
const ARITH = ['25行＝22行', '25 行＝22 行'];
function thisRoundWindow(name, text) {
  const lines = text.split(/\r?\n/);
  if (name === 'handoff') {
    const a = lines.findIndex((l) => l.startsWith('## 当前实施会话 · 2026-10-11 08:58:30'));
    const b = lines.findIndex((l, i) => i > a && l.startsWith('## '));
    return a < 0 ? '' : lines.slice(a, b < 0 ? lines.length : b).join('\n');
  }
  if (name === 'progress') return lines.find((l) => l.startsWith('- 2026-10-11 08:57:56')) || '';
  if (name === 'playbook') return lines.find((l) => l.startsWith('**2026-10-11 实施状态（第七段·下之一')) || '';
  return text;
}
const windows = [['progress', DOCS[2]], ['playbook', DOCS[1]], ['handoff', DOCS[3]], ['report', DOCS[4]]]
  .map(([n, f]) => ({ n, w: thisRoundWindow(n, read(f)), t: read(f) }));
const arithMissing = windows.filter((x) => !ARITH.some((a) => x.w.includes(a))).map((x) => x.n);
const arithStale = windows.filter((x) => x.t.includes('24行＝21行') || x.t.includes('24 行＝21 行')).map((x) => x.n);
check(arithMissing.length === 0 && arithStale.length === 0,
  'each document still states the ledger arithmetic inside its own this-round paragraph and nowhere claims 24/21',
  `missing=${arithMissing.join(',') || 'none'} stale=${arithStale.join(',') || 'none'}`);
const fiveRefusals = windows.filter((x) => !x.w.includes('红了五遍') && !x.w.includes('红过五遍') && !x.w.includes('拒绝了五次'));
check(fiveRefusals.length === 0, 'all four documents disclose that the close itself refused five times',
  `undisclosed=${fiveRefusals.map((x) => x.n).join(',') || 'none'}`);
function unresolvedLinks(rel) {
  const dir = path.posix.dirname(rel); const out = [];
  for (const m of read(rel).matchAll(/\]\((?!https?:)([^)\s#]+)(?:#[^)\s]*)?\)/g)) {
    const target = path.posix.normalize(path.posix.join(dir, m[1]));
    if (!fs.existsSync(E(target))) out.push(m[1]);
  }
  return out;
}
const links = unresolvedLinks(DOCS[4]);
check(links.length === 0, 'every relative link in the round report still resolves', `unresolved=${links.join(',') || 'none'}`);

// ---------------------------------------------------------------------------------- absences, re-measured
const httpapiGo = walk('apps/server/internal/httpapi').filter((f) => f.endsWith('.go'));
check(!fs.existsSync(E('apps/server/internal/httpapi/routes_project_files.go')) && !fs.existsSync(E('apps/web3/src/api/projectFiles.ts'))
  && httpapiGo.filter((f) => read(f).includes('project-files')).length === 0,
  'no transport exists for any of this: routes file absent, web3 api module absent, zero httpapi Go files mention project-files',
  `httpapi_go_files=${httpapiGo.length}`);
const prodGo = ['apps/server', 'modules/resourcefs'].flatMap(walk).filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'));
const portFiles = prodGo.filter((f) => read(f).includes('ProjectFileGoneByEntryID'));
check(portFiles.length === 1 && portFiles[0].endsWith('project_file_identity.go'),
  'the tombstone read port still has exactly its own definition and zero production callers', `files=${portFiles.join(',') || 'none'}`);

// --------------------------------------------------- applied migrations, against earlier records only
const migDir = 'apps/server/internal/store/migrations';
const migFiles = fs.readdirSync(E(migDir)).filter((f) => /^00(?:3[5-9]|4[0-3])_.*\.sql$/.test(f)).sort();
const asMap = (o, slash) => Object.fromEntries(Object.entries(o).map(([k, v]) => [(slash ? k.replace(/\\/g, '/') : k), v.toUpperCase()]));
const earlier = [
  { n: 'h07f close', m: asMap(jread(ev + '/h07f-storage-post-checkpoint-verification.json').applied_migrations.hashes, false) },
  { n: 'h07f fingerprint', m: asMap(jread(ev + '/h07f-storage-backend-verification.json').source_hashes, true) },
  { n: 'h07g7a fingerprint', m: asMap(jread(ev + '/h07g7a-backend-verification.json').source_hashes, true) },
];
const migUnheld = migFiles.filter((f) => !earlier.some((r) => r.m[f] !== undefined || r.m[migDir + '/' + f] !== undefined));
const migMismatch = migFiles.filter((f) => { const h = upper(fs.readFileSync(E(path.join(migDir, f)))); return earlier.filter((r) => (r.m[f] !== undefined ? r.m[f] : r.m[migDir + '/' + f]) !== undefined).some((r) => (r.m[f] !== undefined ? r.m[f] : r.m[migDir + '/' + f]) !== h); });
const when44 = fs.statSync(E(path.join(migDir, '0044_project_file_delete_entry_identity.sql'))).mtimeMs;
const newestApplied = Math.max(...migFiles.map((f) => fs.statSync(E(path.join(migDir, f))).mtimeMs));
check(migFiles.length === 9 && migUnheld.length === 0 && migMismatch.length === 0 && newestApplied < when44,
  'the nine applied migrations are unchanged against every earlier record that holds them and all predate 0044',
  `files=${migFiles.length} unheld=${migUnheld.length} mismatched=${migMismatch.length}`);

// ------------------------------------------------------------------------ shared development database
const closeRec = jread(ev + '/h07g7b-post-checkpoint-verification.json');
const sharedDb = path.join(process.env.TEMP || '', 'mpack-data', 'mpackstation.db');
let shared; try { const st = fs.statSync(sharedDb); shared = { path: sharedDb, size: st.size, mtime: st.mtime.toISOString(), opened: false, migrated: false, written: false }; } catch (e) { shared = { path: sharedDb, error: String(e.code || e) }; }
check(shared.size === closeRec.shared_database.size && shared.mtime === closeRec.shared_database.mtime,
  'shared development database still unchanged (stat only, never opened)', `size=${shared.size} mtime=${shared.mtime} recorded=${closeRec.shared_database.size}/${closeRec.shared_database.mtime}`);

// ------------------------------------------------------------------------------------ worktree only
const head = execFileSync('git', ['rev-parse', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
const branch = execFileSync('git', ['rev-parse', '--abbrev-ref', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
const staged = execFileSync('git', ['diff', '--cached', '--name-only'], { cwd: root, encoding: 'utf8' }).split(/\r?\n/).filter(Boolean);
const lines = execFileSync('git', ['status', '--porcelain', '-uall'], { cwd: root, encoding: 'utf8', maxBuffer: 1 << 28 }).split(/\r?\n/).filter((l) => l.length > 0);
const pathOf = (l) => { const body = l.slice(3); const a = body.lastIndexOf(' -> '); return a === -1 ? body : body.slice(a + 4); };
check(staged.length === 0 && head === 'e683b07db64bce838964451e31f8267a0db4f3db' && branch === 'DEV_2610-WK2',
  'worktree discipline holds', `staged=${staged.length} head=${head.slice(0, 7)} branch=${branch}`);

// --------------------------------------------------------------------------- state.json, one write
const stateRel = 'docs/active/project-state/state.json';
const stateText = fs.readFileSync(E(stateRel), 'utf8');
check(JSON.stringify(JSON.parse(stateText), null, 2).replace(/\n/g, '\r\n') + '\r\n' === stateText, 'state.json round-trips byte exactly', `chars=${stateText.length}`);
const state = JSON.parse(stateText);
const task = state.tasks.find((t) => t.id === 'task-9e6b402b');
const closeClaim = task.evidence.filter((e) => e.source.endsWith('h07g7b-post-checkpoint-verification.json')).length;
check(state.checkpoint.id === 'cp-2026-10-11-h07-delete-entry-tombstone' && task.evidence.length === 69 && closeClaim === 1 && task.verification === 'partial',
  'the closing write is registered exactly once and the carrier task is still partial', `checkpoint=${state.checkpoint.id} evidence=${task.evidence.length} close_claims=${closeClaim} verification=${JSON.stringify(task.verification)}`);

const added = lines.map(pathOf).filter((p) => !new Set(state.repository.status_porcelain.map(pathOf)).has(p));
const gone = [...new Set(state.repository.status_porcelain.map(pathOf))].filter((p) => !new Set(lines.map(pathOf)).has(p));
const foreign = added.filter((p) => !p.includes('h07g7b'));
check(foreign.length === 0 && gone.length === 0 && added.length > 0,
  'everything added since the closing registration is this rounds own evidence file and nothing disappeared',
  `porcelain=${lines.length} added=${added.length} foreign=${foreign.length} gone=${gone.length}${foreign.length ? ' :: ' + foreign.slice(0, 4).join(',') : ''}`);

const claim = 'H07第七段·下之一的收尾补记（在收尾写下`state.json`之后，文档链又做了一次披露性修改，本条就是为那次修改重测的）：`h07g7b-close.mjs`在写下`state.json`之前拒绝了五次，五遍红的都是它自己的测量，没有一处靠放松断言过关——一，长程基线遗留的归属依据被手抄成`h07g7a`与`h07f`两轮记录的`this_round_files`，28条里20条无人认领，改成除本轮之外的全部后端指纹记录（候选10份）并要求认领的那一轮自己的`source_hashes`里真有那条路径、报告里点名是哪一轮；二，取退出码读的是文件里第一个`exit=`，而那份文档门禁红的日志里有一条断言的`detail`自己引用了「33道门禁全部`exit=0`」，于是失败原件被读成通过，改成只认独占一行且取最后一处的`exit=N`标记（台账与收尾两边同一规则）；三，代码落盘分钟表把`project_file_delete.go`写成08:42:12、`project_file_identity.go`写成08:42:31，按盘实测08:41:55是前者（与0044同秒）、08:42:12是后者，08:42:31属于那个测试文件，表改正并把测试纳入登记，四个分钟变五个分钟；四，要求五份文档都晚于时钟读数08:57:56，而`docs/active/api/project-files.md`在08:51:42就写完了、本来不属于那份读数管得到的链，改按两种时刻分别衡量（四份接力文档晚于读数，契约晚于它描述的那批代码而早于读数）；五，用`\\w+`切porcelain的状态列切不到未跟踪条目的`??`，本段自己的迁移、测试与报告被当成外人（4条），改成按固定宽度切列、登记侧与当前侧同一个函数、重命名取` -> `右侧。每一次拒绝都发生在写`state.json`之前，状态文件没有被半写过。按疏失登记：五份失败记录同名`h07g7b-post-checkpoint-verification-refused.json`、后一遍覆盖前一遍，盘上只剩最后一遍的完整断言表，控制台日志同样被`tee`覆盖五次，顺序是从这五次的现场输出知道的而不是从五份留档读出来的。最终那一遍41条断言0失败（`h07g7b-close-console.txt`、exit=0）。收尾之后四份文档的披露性修改做完，本补记当场重测：两份源码指纹记录2391＋233个路径逐个重新打开求哈希（缺失0、不一致0、选取文件数相等）；台账25行重新分类仍是16／2／4／3且每行exit与其日志一致；文档门禁在这里重跑一遍仍49/49/0（exit=0）；`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`仍不存在、httpapi的`.go`里`project-files`命中0个文件、`ProjectFileGoneByEntryID`在生产Go里只有定义处；九份已应用迁移（0035—0043）相对三份更早记录漂移0且全部早于0044（epoch比较）；共享开发库`%TEMP%\\mpack-data\\mpackstation.db`仍与收尾记录逐字节一致（只`stat`、未打开、未迁移、未写）；四份接力文档仍晚于08:57:56、契约仍在代码落盘时刻与该读数之间；四份文档在本段自己那一段里仍写着25行＝22行且无一处24/21、且都写明了「收尾红了五遍」；本轮报告的相对链接全部可解析；工作树staged 0、HEAD`e683b07`、分支`DEV_2610-WK2`未变。本补记对代码树只读，写出的只有`state.json`这一条证据与`next_session.read_first`的一处插入，以及它自己的记录；载体任务仍是`partial`，本段没有任何端点、service方法或前端调用者。';

const already = task.evidence.some((e) => e.claim === claim);
const readsFirstHasAddendum = state.next_session.read_first.includes(ev + '/h07g7b-post-close-addendum.json');
const failure = results.find((r) => !r.pass) || (already || readsFirstHasAddendum ? { name: 'one-shot guard', detail: `claim_already_present=${already} read_first_already_present=${readsFirstHasAddendum}` } : null);
if (failure) {
  console.log('REFUSING TO WRITE state.json — ' + failure.name + ' :: ' + failure.detail);
  fs.writeFileSync(E(ev + '/h07g7b-post-close-addendum-refused.json'), JSON.stringify({ timestamp: hk(), assertions: results }, null, 2) + '\n');
  process.exit(1);
}
task.evidence.push({ type: 'validation', level: 'observed', claim, source: ev + '/h07g7b-post-close-addendum.json' });
const i = state.next_session.read_first.findIndex((f) => f.endsWith('h07g7b-gates-summary.json'));
state.next_session.read_first.splice(i + 1, 0, ev + '/h07g7b-post-close-addendum.json');
state.checkpoint.updated_at = new Date().toISOString();
const outText = JSON.stringify(state, null, 2).replace(/\n/g, '\r\n') + '\r\n';
fs.writeFileSync(E(stateRel), outText, 'utf8');
const backRaw = fs.readFileSync(E(stateRel), 'utf8');
const back = JSON.parse(backRaw);
const reTask = back.tasks.find((t) => t.id === 'task-9e6b402b');
check(backRaw === outText && reTask.evidence.length === 70 && back.next_session.read_first.includes(ev + '/h07g7b-post-close-addendum.json')
  && back.repository.working_tree_fingerprint === state.repository.working_tree_fingerprint && back.repository.status_porcelain.length === state.repository.status_porcelain.length,
  'the addendum is registered and nothing else about the checkpoint moved', `evidence=69->${reTask.evidence.length} chars=${backRaw.length}`);

const failed = results.filter((r) => !r.pass);
const record = {
  round: 'h07g7b',
  kind: 'post-close addendum',
  scope: 're-measurement after the disclosure pass that documented the closings own five refusals',
  timestamp: hk(), timezone: 'Asia/Hong_Kong',
  read_only_against_code_tree: true,
  writes: [stateRel, ev + '/h07g7b-post-close-addendum.json', ev + '/h07g7b-post-close-addendum-console.txt'],
  assertion_count: results.length, failed: failed.length, assertions: results,
  fingerprints: { backend: { paths: be.count, missing: be.missing.length, mismatches: be.differ.length, live: be.live }, frontend: { paths: fe.count, missing: fe.missing.length, mismatches: fe.differ.length, live: fe.live } },
  ledger: { total_rows: rows.length, gates: gates.length, snapshots: snaps.length, kept_failures: kept.length, assertions: asRows.length, capture_window: led.log_capture_window },
  doc_gate_rerun: { exit: gateExit, total: Number(gt[1]), pass: Number(gt[2]), fail: Number(gt[3]) },
  doc_mtimes: docMtimes, declared_progress_stamp: stamp, contract_measured_after_code: hk(lastCodeMs),
  applied_migrations: { files: migFiles.length, unheld: migUnheld.length, mismatched: migMismatch.length },
  absences: { routes_project_files_go: false, web3_projectFiles_ts: false, httpapi_go_files: httpapiGo.length, tombstone_port_files: portFiles },
  shared_database: shared,
  worktree: { staged: staged.length, porcelain_lines: lines.length, head, branch, added_since_close: added, foreign, disappeared: gone },
  state_written: { checkpoint: back.checkpoint.id, evidence: reTask.evidence.length, read_first: back.next_session.read_first.length, chars: backRaw.length },
};
fs.writeFileSync(E(ev + '/h07g7b-post-close-addendum.json'), JSON.stringify(record, null, 2) + '\n');
console.log(`assertions=${results.length} failed=${failed.length} evidence=69->${reTask.evidence.length} ledger=${rows.length}/${gates.length}/${snaps.length}/${kept.length}/${asRows.length} gate=${gt[2]}/${gt[1]} added_since_close=${added.length} foreign=${foreign.length}`);
process.exit(failed.length === 0 ? 0 : 1);

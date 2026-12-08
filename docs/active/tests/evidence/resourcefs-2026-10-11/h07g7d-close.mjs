// H07 slice seven-d (contract precondition 6 · the eight project-file HTTP endpoints): the closing verifier.
//
// Nothing here inherits the ledger's or the documentation gate's conclusions. Every figure is re-opened from
// the tree and from the records on disk at the moment state.json is written: both fingerprint records replayed
// path by path, the delta against the previous segment recomputed in the records' own key space, the
// documentation gate and the ledger assembly both re-executed as subprocesses rather than quoted, this round's
// landing re-measured in the tree (and so is the half that must still be absent), the applied migrations
// compared against records written *before* this round, the shared development database stat-ed and compared
// against the previous segment's own closing record, and the worktree diffed path by path against the list
// state.json registers. One write, and it refuses if any assertion below fails.
//
//   cd /d/workIn/mPackStation && node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7d-close.mjs
//
// Read-only against the code tree: it does not build, does not test, does not open the database, does not stage.
import crypto from 'node:crypto';
import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const ev = 'docs/active/tests/evidence/resourcefs-2026-10-11';
const E = (rel) => path.join(root, rel.replace(/\//g, path.sep));
const read = (rel) => fs.readFileSync(E(rel), 'utf8');
const jread = (rel) => JSON.parse(read(rel));
const sha256 = (buf) => crypto.createHash('sha256').update(buf).digest('hex');
const upper = (buf) => sha256(buf).toUpperCase();
const hk = (ms) => new Date((ms === undefined ? Date.now() : ms) + 8 * 3600e3).toISOString().replace('T', ' ').slice(0, 19);
const lastExit = (text) => { const all = [...text.matchAll(/^exit=(-?\d+)[ \t]*$/gm)]; return all.length ? Number(all[all.length - 1][1]) : null; };
const git = (...args) => execFileSync('git', args, { cwd: root, maxBuffer: 1 << 28 }).toString().replace(/\r/g, '');
const mtimeMs = (rel) => fs.statSync(E(rel)).mtimeMs;

const results = [];
const check = (cond, name, detail) => results.push({ pass: !!cond, name, detail: String(detail) });

const STAMP = '2026-10-11 14:35:19';
const ROUTES = 'apps/server/internal/httpapi/routes_project_files.go';
const ROUTEST = 'apps/server/internal/httpapi/routes_project_files_test.go';
const HTTP = 'apps/server/internal/httpapi/httpapi.go';
const SVC = 'apps/server/internal/service/project_file_service.go';
// The three files this round declares. The fingerprint record must agree with exactly this set and nothing else.
const DECLARED = [ROUTES, ROUTEST, HTTP];
const DECLARED_BK = DECLARED.map((p) => p.replace(/\//g, '\\'));
const REPORT = 'docs/active/project-state/history/2026-10-11-h07-httpapi-project-file-endpoints-session-summary.md';
const CAPABILITY = 'docs/active/project-state/capability-status.md';
const CONTRACT = 'docs/active/api/project-files.md';
const PLAYBOOK = 'docs/active/architecture/resourcefs-agent-playbook.md';
const PROGRESS = 'docs/active/issues/backend-project-filesystem-progress.md';
const HANDOFF = 'docs/active/project-state/HANDOFF.md';
const README = 'docs/active/README.md';
const DOCS = [CONTRACT, PLAYBOOK, PROGRESS, HANDOFF, CAPABILITY, REPORT, README];
const RELAY = [PLAYBOOK, PROGRESS, HANDOFF, CAPABILITY, REPORT];
const CHECKPOINT = 'cp-2026-10-11-h07-httpapi-project-file-endpoints';
const CARRIER = 'task-9e6b402b';
const stateRel = 'docs/active/project-state/state.json';
const RECORD = ev + '/h07g7d-post-checkpoint-verification.json';
const REFUSED = ev + '/h07g7d-post-checkpoint-verification-refused.json';
const GATE_LOG = ev + '/h07g7d-doc-anchors-inside-close.txt';

// Two files the previous segment's addendum wrote *after* it had registered its own worktree, so they arrive
// here as additions without being this segment's work. The addendum named both of them in advance; naming
// them one by one is the point — a prefix rule would have absorbed anything else that turned up.
const PRIOR_SEGMENT_WRITES = [
  ev + '/h07g7c-doc-anchors-after-addendum.txt',
  ev + '/h07g7c-post-close-addendum.json',
];

// ------------------------------------------------------------------ fingerprints, re-opened path by path
const be = jread(ev + '/h07g7d-backend-verification.json');
const fe = jread(ev + '/h07g7d-frontend-verification.json');
check(be.round === 'h07g7d' && fe.round === 'h07g7d', 'both fingerprint records are this round\'s',
  `backend=${be.round} frontend=${fe.round}`);
check(String(be.key_style).includes('backslashes') && String(fe.key_style).includes('backslashes'),
  'both records declare the backslash key space this script must use',
  `backend="${String(be.key_style).slice(0, 70)}"`);
const replay = (rec, label) => {
  const keys = Object.keys(rec.source_hashes);
  let missing = 0, drift = 0;
  for (const k of keys) {
    const abs = path.join(root, k);
    if (!fs.existsSync(abs)) { missing += 1; continue; }
    if (upper(fs.readFileSync(abs)) !== rec.source_hashes[k]) drift += 1;
  }
  check(missing === 0 && drift === 0 && keys.length === rec.source_count,
    `${label} fingerprint replays clean`, `paths=${keys.length} source_count=${rec.source_count} missing=${missing} drift=${drift}`);
  return keys;
};
const beKeys = replay(be, 'backend');
replay(fe, 'frontend');

// The delta is measured in the records' own key space. Looking these keys up with forward slashes yields
// undefined on every probe and a comparison between two undefineds silently "passes"; the previous segment's
// first close attempt did exactly that and refused for the wrong reason.
const prev = jread(ev + '/h07g7c-backend-verification.json');
const added = beKeys.filter((k) => !(k in prev.source_hashes));
const changed = beKeys.filter((k) => k in prev.source_hashes && prev.source_hashes[k] !== be.source_hashes[k]);
const removed = Object.keys(prev.source_hashes).filter((k) => !(k in be.source_hashes));
const declaredNotInDelta = DECLARED_BK.filter((k) => !added.includes(k) && !changed.includes(k));
const notDeclared = [...added, ...changed].filter((k) => !DECLARED_BK.includes(k));
check(added.length + changed.length === DECLARED.length && declaredNotInDelta.length === 0 && notDeclared.length === 0 && removed.length === 0,
  'the backend delta against the previous segment is exactly this round\'s three files',
  `added=${added.length} changed=${changed.length} removed=${removed.length} declared_not_in_delta=${declaredNotInDelta.length} not_declared=${notDeclared.length}${notDeclared.length ? ' :: ' + notDeclared.join(',') : ''}`);
check(be.this_round_files.length === 3 && DECLARED.every((f) => be.this_round_files.some((t) => t.replace(/\\/g, '/').endsWith(f))),
  'the record\'s own this_round_files names the same three files', `${JSON.stringify(be.this_round_files)}`);

// --------------------------------------------------------------------- both gates re-executed, not quoted
const gateStart = Date.now();
const gate = spawnSync(process.execPath, [E(ev + '/h07g7d-doc-anchors.mjs')], { cwd: root, encoding: 'utf8', maxBuffer: 1 << 28 });
const gateOut = (gate.stdout ?? '') + (gate.stderr ?? '');
fs.writeFileSync(E(GATE_LOG), gateOut.replace(/\r/g, '') + `exit=${gate.status}\n`);
const gateCounts = (gateOut.match(/^total=(\d+) pass=(\d+) fail=(\d+)$/m) ?? []).slice(1).map(Number);
check(gate.status === 0 && gateCounts.length === 3 && gateCounts[1] === gateCounts[0] && gateCounts[2] === 0,
  'the documentation gate re-executed inside the close is green',
  `exit=${gate.status} counts_read=${gateCounts.length} total=${gateCounts[0]} pass=${gateCounts[1]} fail=${gateCounts[2]} log=${GATE_LOG}`);
const docsNewerThanGate = DOCS.filter((d) => mtimeMs(d) > gateStart);
check(docsNewerThanGate.length === 0, 'no live document was edited after the gate read it',
  `newer_than_gate=${docsNewerThanGate.length}${docsNewerThanGate.length ? ' :: ' + docsNewerThanGate.join(',') : ''}`);

const ledgerRun = spawnSync(process.execPath, [E(ev + '/h07g7d-gates-summary.mjs')], { cwd: root, encoding: 'utf8', maxBuffer: 1 << 28 });
const ledgerOut = (ledgerRun.stdout ?? '') + (ledgerRun.stderr ?? '');
const ledgerCounts = (ledgerOut.match(/^total=(\d+) pass=(\d+) fail=(\d+)$/m) ?? []).slice(1).map(Number);
const ledgerRows = Number((ledgerOut.match(/^# rows=(\d+)/m) ?? [])[1] ?? NaN);
const unaccounted = Number((ledgerOut.match(/unaccounted=(\d+)/) ?? [])[1] ?? NaN);
check(ledgerRun.status === 0 && ledgerCounts.length === 3 && ledgerCounts[1] === ledgerCounts[0] && ledgerCounts[2] === 0,
  'the ledger assembly re-executed inside the close is green',
  `exit=${ledgerRun.status} total=${ledgerCounts[0]} pass=${ledgerCounts[1]} fail=${ledgerCounts[2]} rows=${ledgerRows}`);
check(unaccounted === 0, 'the ledger still claims every h07g7d log on disk', `unaccounted=${unaccounted} want=0`);
// The ledger writes to the same file every run, so it read the gate log this script just wrote. That is the
// order the two subprocesses are spawned in, and it is asserted rather than assumed.
check(ledgerOut.includes('h07g7d-doc-anchors.txt') && gateOut.includes('total='),
  'the ledger read the gate log this close just produced', `ledger_mentions_gate_log=${ledgerOut.includes('h07g7d-doc-anchors.txt')}`);

// ------------------------------------------------------------------------ this round's landing, re-measured
const httpText = read(HTTP);
const httpLines = httpText.split(/\r?\n/);
const routesText = read(ROUTES);
const routeCount = (text) => text.split(/\r?\n/).filter((l) => l.includes('mux.HandleFunc(')).length;
let allRoutes = 0;
for (const f of fs.readdirSync(E('apps/server/internal/httpapi'))) {
  if (f.endsWith('.go') && !f.endsWith('_test.go')) allRoutes += routeCount(read('apps/server/internal/httpapi/' + f));
}
const pfRoutes = routesText.split(/\r?\n/).filter((l) => l.includes('mux.HandleFunc(') && l.includes('project-files')).length;
check(allRoutes === 145 && pfRoutes === 8 && routeCount(routesText) === 8,
  'the route table holds 145 registrations and the new file contributes the 8 project-file ones',
  `all=${allRoutes} want=145 in_route_file=${routeCount(routesText)} want=8 with_project_files=${pfRoutes} want=8`);
check(httpLines[119].includes('registerProjectFileRoutes(mux, app)'),
  'the one line this round added to httpapi.go is still at :120', `line120="${httpLines[119].trim()}"`);
check(httpLines.filter((l) => l.includes('ErrProjectFile')).length === 0,
  'writeHTTPError grew no project-file sentinel case', `lines=${httpLines.filter((l) => l.includes('ErrProjectFile')).length} want=0`);
check(httpLines[249].includes('var de *service.DomainError') && httpLines[250].includes('if errors.As(err, &de) {'),
  'DomainError is still the first branch of writeHTTPError, ahead of the switch',
  `at250="${httpLines[249].trim()}" at251="${httpLines[250].trim()}" switch_at=${httpLines.findIndex((l) => l === '\tswitch {') + 1}`);
const svcText = read(SVC);
const methods = ['ListProjectFiles', 'GetProjectFile', 'ReadProjectFileContent', 'CreateProjectFile',
  'SaveProjectFile', 'MoveProjectFile', 'DeleteProjectFile', 'ListProjectFileChanges'];
const uncalled = methods.filter((m) => !routesText.includes(`app.${m}(`));
check(uncalled.length === 0, 'the route file calls all eight service methods', `uncalled=${uncalled.length}${uncalled.length ? ' :: ' + uncalled.join(',') : ''}`);
check(svcText.split(/\r?\n/)[987].includes('return &DomainError{Status: 410, Code: "project_file_gone"'),
  '410 is still constructed only in service, at :988', `line988="${svcText.split(/\r?\n/)[987].trim().slice(0, 90)}"`);
const quotedGone = ['apps/server/internal/httpapi/routes_project_files.go', HTTP]
  .reduce((n, f) => n + read(f).split(/\r?\n/).filter((l) => l.includes('"project_file_gone"')).length, 0);
check(quotedGone === 0, 'no production handler hard-codes the 410 code', `quoted_literals=${quotedGone} want=0`);

// --------------------------------------------------------------------------- what must still be absent
check(!fs.existsSync(E('apps/web3/src/api/projectFiles.ts')), 'precondition 7 is still not on the tree',
  `apps/web3/src/api/projectFiles.ts exists=${fs.existsSync(E('apps/web3/src/api/projectFiles.ts'))} want=false`);
const frontCallers = [];
{
  const walk = (dir) => {
    for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
      if (e.isDirectory()) { if (e.name !== 'node_modules' && e.name !== 'dist') walk(path.join(dir, e.name)); continue; }
      if (!/\.(ts|tsx)$/.test(e.name)) continue;
      const p = path.join(dir, e.name);
      if (read(path.relative(root, p).split(path.sep).join('/')).includes('project-files')) frontCallers.push(path.relative(root, p));
    }
  };
  walk(E('apps/web3/src'));
}
check(frontCallers.length === 0, 'no frontend file addresses the project-file endpoints',
  `files=${frontCallers.length} want=0${frontCallers.length ? ' :: ' + frontCallers.join(',') : ''}`);

// -------------------------------------------------------------------------- applied migrations, unchanged
const migDir = 'apps/server/internal/store/migrations';
const migFiles = fs.readdirSync(E(migDir)).filter((f) => /^\d{4}_.*\.sql$/.test(f)).sort();
const nums = migFiles.map((f) => Number(f.slice(0, 4)));
const gaps = [];
for (let i = 0; i < nums.length; i += 1) if (nums[i] !== i + 1) gaps.push(`expected ${i + 1} got ${nums[i]}`);
const storeGo = read('apps/server/internal/store/store.go').split(/\r?\n/);
const constLine = storeGo.findIndex((l) => /^const CurrentSchemaVersion = \d+$/.test(l));
check(migFiles.length === 44 && gaps.length === 0 && constLine + 1 === 41 && storeGo[constLine].endsWith('= 44'),
  'migrations are 0001—0044 with no gap and the constant is 44',
  `files=${migFiles.length} gaps=${gaps.length} const_line=${constLine + 1} const="${storeGo[constLine] ?? ''}"`);
const newestCode = Math.max(...DECLARED.map(mtimeMs));
const migNewer = migFiles.filter((f) => mtimeMs(migDir + '/' + f) >= newestCode);
check(migNewer.length === 0, 'no migration was touched by this round',
  `newest_declared_code=${hk(newestCode)} migrations_newer=${migNewer.length}${migNewer.length ? ' :: ' + migNewer.join(',') : ''}`);
check(!be.this_round_files.some((f) => f.includes('migrations')), 'the fingerprint record declares no migration',
  `${JSON.stringify(be.this_round_files)}`);

// ------------------------------------------------------------------- shared development database, stat only
const snapLine = read(ev + '/h07g7d-shared-db-stat.txt').split(/\r?\n/).find((l) => l.startsWith('shared_data_dir=')) ?? '';
const sharedDir = process.env.MPACK_SHARED_DATA_DIR || (snapLine.match(/shared_data_dir=(\S+)/) ?? [])[1];
check(Boolean(sharedDir), 'the shared data directory is known from the environment or from the recorded snapshot',
  `env=${process.env.MPACK_SHARED_DATA_DIR ?? 'unset'} snapshot="${snapLine.slice(0, 90)}"`);
const priorShared = jread(ev + '/h07g7c-post-checkpoint-verification.json').shared_database;
const dbPath = path.join(sharedDir, 'mpackstation.db');
const walPath = dbPath + '-wal';
const db = fs.statSync(dbPath);
const wal = fs.existsSync(walPath) ? fs.statSync(walPath) : null;
const shared = {
  path: dbPath, size: db.size, mtime: db.mtime.toISOString(),
  wal_size: wal ? wal.size : null, wal_mtime: wal ? wal.mtime.toISOString() : null,
  opened: false, migrated: false, written: false,
};
check(shared.size === priorShared.size && shared.mtime === priorShared.mtime
  && shared.wal_size === priorShared.wal_size && shared.wal_mtime === priorShared.wal_mtime,
  'the shared development database is byte-for-byte where the previous segment left it',
  `size=${shared.size} (prev ${priorShared.size}) mtime=${shared.mtime} (prev ${priorShared.mtime}) wal=${shared.wal_size}/${shared.wal_mtime}`);
check(snapLine.includes('opened=no') && snapLine.includes('migrated=no') && snapLine.includes('written=no'),
  'the battery only stat-ed that database', `${snapLine.slice(snapLine.indexOf('opened='))}`);

// ------------------------------------------------------------------------------ worktree discipline
const porcelain = git('status', '--porcelain', '-uall').split('\n').filter(Boolean);
const wlines = porcelain;
const staged = porcelain.filter((l) => l[0] !== ' ' && l[0] !== '?');
const head = git('rev-parse', 'HEAD').trim();
const branch = git('rev-parse', '--abbrev-ref', 'HEAD').trim();
check(staged.length === 0, 'nothing is staged', `staged=${staged.length} want=0`);
check(head === 'e683b07db64bce838964451e31f8267a0db4f3db' && branch === 'DEV_2610-WK2',
  'HEAD and branch are unchanged and there is no commit', `head=${head} branch=${branch}`);

const stateRaw = read(stateRel);
const state = JSON.parse(stateRaw);
check(JSON.stringify(state, null, 2).replace(/\n/g, '\r\n') + '\r\n' === stateRaw,
  'state.json round-trips byte exactly under its declared format', `chars=${stateRaw.length}`);
const registered = state.repository.status_porcelain;
const registeredPaths = registered.map((l) => l.slice(3));
check(sha256(Buffer.from(registered.join('\n'), 'utf8')) === state.repository.working_tree_fingerprint.replace('sha256:', ''),
  'the registered worktree fingerprint really is the hash of the registered porcelain lines',
  `registered_lines=${registered.length} fingerprint=${state.repository.working_tree_fingerprint.slice(0, 22)}…`);
const liveSet = new Set(wlines.map((l) => l.slice(3)));
const regSet = new Set(registeredPaths);
const addedPaths = [...liveSet].filter((p) => !regSet.has(p));
const gone = [...regSet].filter((p) => !liveSet.has(p));
check(new Set(registeredPaths).size === registeredPaths.length && new Set(wlines.map((l) => l.slice(3))).size === liveSet.size,
  'neither list contains a duplicate path',
  `registered=${registeredPaths.length}/${new Set(registeredPaths).size} live=${wlines.length}/${liveSet.size}`);
check(gone.length === 0, 'nothing that was registered has disappeared', `gone=${gone.length}${gone.length ? ' :: ' + gone.slice(0, 8).join(' | ') : ''}`);
const own = addedPaths.filter((p) => p.includes('h07g7d-') || DECLARED.includes(p) || p === REPORT || p === CAPABILITY || p === README || DOCS.includes(p));
const priorWrites = addedPaths.filter((p) => PRIOR_SEGMENT_WRITES.includes(p));
const foreign = addedPaths.filter((p) => !own.includes(p) && !priorWrites.includes(p));
check(foreign.length === 0 && priorWrites.length === PRIOR_SEGMENT_WRITES.length && addedPaths.length === own.length + priorWrites.length,
  'every path added since the last registration is named: this segment\'s, or the previous addendum\'s two',
  `added=${addedPaths.length} own=${own.length} prior=${priorWrites.length} foreign=${foreign.length}${foreign.length ? ' :: ' + foreign.slice(0, 8).join(' | ') : ''}`);

// -------------------------------------------------------------------------- the document chain, two ways
const stampMs = Date.parse(STAMP.replace(' ', 'T') + '+08:00');
const relayBefore = RELAY.filter((d) => mtimeMs(d) <= stampMs);
check(relayBefore.length === 0, 'all five relay documents were written after this segment\'s clock reading',
  `stale=${relayBefore.length}${relayBefore.length ? ' :: ' + relayBefore.map((d) => `${d}=${hk(mtimeMs(d))}`).join(',') : ''} stamp=${STAMP}`);
const contractBefore = mtimeMs(CONTRACT) <= newestCode;
check(!contractBefore, 'the API contract was written after this round\'s last code landing',
  `contract=${hk(mtimeMs(CONTRACT))} newest_code=${hk(newestCode)}`);
for (const [name, rel, needles] of [
  ['the report', REPORT, ['第七段·下之三', '第 6 条', 'routes_project_files.go', '81 条 0 红']],
  ['the capability handoff', CAPABILITY, ['没有任何组件在调用它', '八条端点因此没有前端调用者', '登记扫描']],
  ['the handoff', HANDOFF, ['H07第七段·下之三', 'capability-status.md', '81条0红']],
  ['the progress record', PROGRESS, ['本轮阶段记录 · 2026-10-11 14:35:19', 'capability-status.md']],
  ['the contract', CONTRACT, ['本条已于 2026-10-11 落地']],
]) {
  const text = read(rel);
  const missing = needles.filter((n) => !text.includes(n));
  check(missing.length === 0, `${name} carries what this round put in it`, `missing=${missing.join(' / ') || 'none'}`);
}
check(read(HANDOFF).includes(CAPABILITY.split('/').pop()) && read(PROGRESS).includes('capability-status.md') && read(README).includes('capability-status.md'),
  'three documents point the next reader at the capability handoff', 'HANDOFF/progress/README all link capability-status.md');

// --------------------------------------------------------------------------- the counts, out of the logs
const focusLog = read(ev + '/h07g7d-httpapi-focus.txt');
const focusPass = focusLog.split(/\r?\n/).filter((l) => /^--- PASS/.test(l)).length;
const focusFail = focusLog.split(/\r?\n/).filter((l) => /^--- FAIL/.test(l)).length;
check(focusPass === 10 && focusFail === 0 && lastExit(focusLog) === 0,
  'the focused httpapi regression is 10 PASS / 0 FAIL', `pass=${focusPass} fail=${focusFail} exit=${lastExit(focusLog)}`);
const unregLog = read(ev + '/h07g7d-unregistered-copy.txt');
const unregFail = unregLog.split(/\r?\n/).filter((l) => /^--- FAIL/.test(l)).length;
const unregPass = unregLog.split(/\r?\n/).filter((l) => /^--- PASS/.test(l)).length;
const envelopes = unregLog.split('"code":"not_found"').length - 1;
check(unregFail === 9 && unregPass === 1 && envelopes === 9 && lastExit(unregLog) === 1,
  'deleting only the registration line fails nine of the ten tests with nine fallback envelopes',
  `FAIL=${unregFail} PASS=${unregPass} not_found=${envelopes} exit=${lastExit(unregLog)}`);
const redLog = read(ev + '/h07g7d-routes-red.txt');
check(lastExit(redLog) === 1 && redLog.includes('[build failed]') && redLog.includes('httpapi.go:120:2: undefined: registerProjectFileRoutes')
  && redLog.includes('temp copy removed:'),
  'the test-first red is a build failure in a temp copy that was removed',
  `exit=${lastExit(redLog)} undefined_lines=${redLog.split('undefined:').length - 1} first="${(redLog.split(/\r?\n/).find((l) => l.includes('undefined:')) ?? '').trim()}"`);
const web3 = read(ev + '/h07g7d-web3-suite.txt');
const w3 = (k) => Number((web3.split(/\r?\n/).find((l) => l.includes(`ℹ ${k} `)) ?? '').split(`ℹ ${k} `)[1]?.split(' ')[0] ?? NaN);
check(w3('tests') === 130 && w3('pass') === 130 && w3('fail') === 0,
  'the web3 contract suite is untouched and still 130/130', `tests=${w3('tests')} pass=${w3('pass')} fail=${w3('fail')}`);
check(fe.source_count === 233 && fe.this_round_files.length === 0,
  'this round changed no frontend file', `frontend_sources=${fe.source_count} this_round_files=${fe.this_round_files.length}`);

// ---------------------------------------------------------------------------- state.json, one write
const task = state.tasks.find((t) => t.id === CARRIER);
check(Boolean(task) && task.verification === 'partial', 'the carrier task is found and still partial',
  `id=${task?.id} status=${task?.status} verification=${task?.verification} evidence=${task?.evidence.length} related=${task?.related_files.length}`);
const evidenceBefore = task.evidence.length;
const relBefore = task.related_files.length;
const nowIso = new Date().toISOString();

const claimLanding = `H07第七段·下之三落地的是契约「实现本契约所需的改动」第6条：\`apps/server/internal/httpapi/routes_project_files.go\`（277行，新增）给出八条项目文件端点，\`routes_project_files_test.go\`（589行，新增）给出10条传输回归，\`httpapi.go\`只多了一行——\`:120\`的\`registerProjectFileRoutes(mux, app)\`。契约把「哪一个失败挣得412、409、422」全判给了service，所以这个handler不做任何需要磁盘或日志才能做的判断，唯一由它自己回答的是结构性拒绝（缺\`If-Match\`、\`If-Match\`不是带引号的64位小写十六进制、base64解不开），一律走\`service.ErrInvalidArgument\`→400且**不带\`details\`**，因为契约把每个码的details键表的唯一来源钉在service的构造器上。四个传输决定各配一条「另一种写法为什么不行」：指纹解析器另起一个（\`parseIfMatchFingerprint:215\`）而不加宽整数版\`parseIfMatch\`（\`httpapi.go:182\`原样保留）；\`etagToken:231\`只认引号对，裸值与\`*\`因此是400；\`reused\`嵌进\`projectFileWriteResponse:196\`（3处写入回体）而不另造形状；DELETE的204没地方挂\`reused\`，handler把service仍返回的bool丢掉（\`:184\`），契约记为定夺而非疏漏。304只出现在取字节这一条（\`:82-85\`），\`Cache-Control: private, no-store\`由\`projectFileNoStore:201\`一处发出（字面量1次、调用7次）。**410从此对外可达，而\`writeHTTPError\`新增0个case**：\`DomainError\`仍是那个大switch之前的第一分支（\`:250-251\`早于\`:260\`），生产handler里\`"project_file_gone"\`字面量0处，构造点仍只在service\`:988\`。注册表从137条升到145条、其中8条指向项目文件；\`project-files\`字面量与\`ProjectFile\`符号各只出现在1个生产文件里（就是新路由文件），而\`httpapi.go\`里\`ProjectFile\`的唯一一次出现就是\`:120\`那行注册。第7条一个字没动：\`apps/web3/src/api/projectFiles.ts\`不在树上，八条端点没有任何前端调用者，前端源码指纹233个文件零改动。`;
const claimClose = `H07第七段·下之三的收尾核验（本条就是它写的记录）：\`state.json\`按原格式回写——CRLF、两空格缩进、逐字节往返一致，回写前断言旧工作树指纹确实等于对旧\`status_porcelain\`按\`\\n\`连接求出的哈希。逐项重测而不是继承台账或文档门禁的结论：两份源码指纹记录里${beKeys.length}＋${fe.source_count}个路径逐个重新打开求哈希（缺失0、漂移0），相对上一段\`h07g7c\`的delta在记录自己的反斜杠键空间里重算，仍是新增${added.length}＋改动${changed.length}＝本轮声明的3个文件、移除${removed.length}、解释不了0条。**文档门禁与台账汇编都在这里作为子进程重新执行**而不是引用旧日志：门禁${gateCounts[0]}/${gateCounts[1]}/${gateCounts[2]}（日志\`h07g7d-doc-anchors-inside-close.txt\`）并当场断言没有一份活文档晚于门禁那一次读取；台账${ledgerCounts[0]}/${ledgerCounts[1]}/${ledgerCounts[2]}、${ledgerRows}行、盘上\`h07g7d-*.txt\`无人认领0份。本轮落地在树里重新量过：145条注册里8条指向项目文件、\`:120\`那行注册还在原位、\`writeHTTPError\`里\`ErrProjectFile\`0行、\`DomainError\`分支仍早于switch、八个service方法都被路由文件调用、410仍只在service\`:988\`构造、生产handler里410码字面量0处。「还不存在」的那一侧也重新量过：web3客户端不在树上，\`apps/web3/src\`下没有任何\`.ts/.tsx\`出现\`project-files\`。迁移未动：44个文件0001—0044无缺号、常量44在\`store.go:41\`、没有任何迁移文件的mtime晚于本轮最新代码文件（${hk(newestCode)}）。计数从日志本身重数：httpapi定向10 PASS／0 FAIL、只删注册行那份拷贝9 FAIL／1 PASS且9个\`not_found\`信封、test-first那份红是\`[build failed]\`＋\`httpapi.go:120:2: undefined: registerProjectFileRoutes\`＋临时拷贝已删、web3仍130/130、前端指纹零改动。共享开发库此刻size与mtime与上一段收尾记录逐格一致（仍只\`stat\`：\`opened=no migrated=no written=no\`），那边仍是schema 39、0040—0044未在那里应用；本轮未起停\`scripts/dev.ps1\`/\`dev-stop.ps1\`、未触碰\`%TEMP%\\mpack-data\`。文档链按两种时刻分别衡量：五份接力文档都晚于本段声明的时钟读数${STAMP}，API契约晚于本轮最后一个代码落盘时刻。工作树纪律：staged 0、HEAD\`${head.slice(0, 7)}\`与分支\`${branch}\`未变、无提交或推送；porcelain\`-uall\`现在${wlines.length}行，相对\`state.json\`登记的那${registered.length}行清单新增${addedPaths.length}条、消失${gone.length}条、无重复路径，其中${own.length}条属于本段（2个新Go＋本轮报告＋按能力写的交接快照\`capability-status.md\`＋\`docs/active/README.md\`的一行索引＋\`h07g7d\`前缀的证据与脚本），另${priorWrites.length}条是上一段补记在自己登记之后落盘的写（逐条点名：${PRIOR_SEGMENT_WRITES.map((p) => p.split('/').pop()).join('、')}），外人写进来的${foreign.length}条。本轮登记的脚本自身毛病：文档门禁首跑3条红里2条是它自己的判据写错（把「只有一个生产文件出现\`ProjectFile\`符号」当判据，而本轮多的那行正是注册调用；要求\`route_not_found\`一次都不出现，而它还在记录它不存在的那句注释里），同一条检查还把\`walk()\`写在遍历顶层条目的循环里、一个文件报成5个；第二遍栽在自己造的\`SyntaxError: Identifier 'unrefuted' has already been declared\`上，那份console被同名重跑覆盖（77条那遍的绿留在\`h07g7d-doc-anchors-second-attempt.txt\`）；台账汇编首跑3条红也全是它自己的（\`total= pass= fail=\`取下标取错一位、以及一条按日志里不存在的措辞去文档里找）；三处都改的是检查而不是断言。门禁量不到的一处由逐行读发现：进度记录本节最后那段「未验收与保留」原是上一段的拷贝，尾部仍写着「下一步顺序：第6条→第7条」与「下之二不等于FS-02完成」，已重写。**另有一处树上真缺陷不是本轮造成的**：\`HANDOFF.md\`「2026-10-08那一段的验证条目」链向\`go-vet-vcs-assets.txt\`，该文件在\`docs/\`下任何位置都不存在（同一行另外三个都在），本轮不改那条继承来的引用，改成按名字把缺陷钉住并断言本轮没有添新的死链；同时发现三份文档按绝对行号引\`HANDOFF.md\`（\`:524\`此刻已是\`:538\`、\`:730\`已是\`:732\`），五处改成内容定位符并把「不许按绝对行号引HANDOFF」钉进门禁。**没有跑\`-race\`**（本机cgo缺gcc），本段不声称竞态证据。八条端点没有任何运行时证据：共享栈未起停、没有一次真实请求打过它们。这一段没有把任何任务的验收状态改成通过，载体任务仍是\`partial\`。`;

const relNew = [...DECLARED, REPORT, CAPABILITY, README, ev + '/h07g7d-gates-summary.txt', ev + '/h07g7d-doc-anchors.txt', RECORD];
const addedRel = relNew.filter((f) => !task.related_files.includes(f));
task.evidence.push(
  { type: 'implementation', level: 'observed', claim: claimLanding, source: REPORT },
  { type: 'validation', level: 'observed', claim: claimClose, source: RECORD },
);
task.related_files.push(...addedRel);
task.updated_at = nowIso;
state.checkpoint.id = CHECKPOINT;
state.checkpoint.updated_at = nowIso;
state.checkpoint.context_completeness = 'partial';
state.checkpoint.note = `H07第七段·下之三落地的是契约「实现本契约所需的改动」第6条：httpapi的八条项目文件端点（\`routes_project_files.go\` 277行＋\`routes_project_files_test.go\` 589行＋\`httpapi.go\`的一行注册），第7条一个字没动。handler不做任何需要磁盘或日志才能做的判断——契约已把412/409/422的判据全交给service的八个方法与\`*service.DomainError\`翻译层，所以\`writeHTTPError\`新增0个case，410\`project_file_gone\`从此对外可达而生产handler里那个码的字面量是0处；handler唯一自己回答的是结构性拒绝（缺\`If-Match\`、指纹形状不对、base64解不开），一律\`service.ErrInvalidArgument\`→400且不带\`details\`，因为details键表的唯一来源必须在service。传输层的四个决定：另起\`parseIfMatchFingerprint\`而不加宽整数版\`parseIfMatch\`（同一个header名在别处寻址整数修订号，一个两种都收的解析器只会把陈旧的整数期望悄悄当成指纹放行）；\`etagToken\`只认引号对（裸值与\`*\`是400）；\`reused\`嵌进\`projectFileWriteResponse\`而不另造形状（同一条目在列表/元信息/写入三种答案里不可能出现两套键名）；DELETE的204丢掉那个bool（契约定夺）。304只在取字节这一条，\`Cache-Control: private, no-store\`一处发出。注册表137→145条、其中8条指向项目文件。中心主张从两个方向证伪：删掉整个文件得到编译红（\`httpapi.go:120:2: undefined: registerProjectFileRoutes\`），**只删那一行注册**得到9 FAIL／1 PASS＋9个\`not_found\`信封——第二道才是判据，它顺手抓出覆盖面测试原先断言一个全树不存在的错误码\`route_not_found\`（一个永远不会红的断言等于没有断言），已改成\`not_found\`。第7条未动：\`apps/web3/src/api/projectFiles.ts\`不在树上，八条端点没有任何前端调用者，前端指纹233个文件零改动；登记扫描仍不存在（07:14之前登记的行\`entry_id\`仍是\`NULL\`、既有目录在\`project_file_directories\`里没有行），所以今天能被这八条地址服务的只有写入链路新登记的内容。**八条端点没有任何运行时证据**：共享栈未起停、共享运行库仍是schema 39（0040—0044只在代码树里）、本轮对它只\`stat\`，\`%TEMP%\\mpack-data\`未触碰（重启、迁移或目录重建须取得用户当轮明示）；\`-race\`本机不可用。没有新增migration、未编辑任何已应用迁移、未新增依赖、staged 0、HEAD与分支未变、无提交或推送。本轮还写了一份**按能力**而不是按H步写的交接快照\`docs/active/project-state/capability-status.md\`（哪些能力已实现／哪些没有／三个卡点／下一步三个选项各需什么授权），HANDOFF、README与进度记录都指向它。门禁：电池23道spawned门禁（18道\`exit=0\`＋2道按形状验收的证伪红＋3行快照，\`unexpected_failures=0\`），汇编台账\`h07g7d-gates-summary.txt\`35行、汇编脚本56条断言0红（含「盘上34份\`h07g7d-*.txt\`无一无人认领」与「活文档引用的每个数字都从日志读回来对上」两条），文档门禁81条0红且在收尾里重新执行一遍。源码指纹后端${beKeys.length}（相对\`h07g7c\`只多本轮声明的3个文件）、前端${fe.source_count}（零改动）。下一步顺序：第7条（web3的zod、夹具与\`*-contract.test.mjs\`）→登记扫描须先于真实包验收完成→起停共享栈做八条端点的运行时验收（需用户当轮明示）。H07第七段·下之三不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01、H02四段、H03与H07前七段各自验收仍pending，H04需用户当轮明示才开工。`;
state.repository.status_porcelain = wlines;
state.repository.working_tree_fingerprint = 'sha256:' + sha256(Buffer.from(wlines.join('\n'), 'utf8'));
state.repository.staged_paths = [];
state.repository.head = head;
state.repository.branch = branch;
state.next_session.recommended_item = CARRIER;
const FIRST = [CAPABILITY, REPORT, RECORD];
state.next_session.read_first = [...FIRST, ...state.next_session.read_first.filter((p) => !FIRST.includes(p))];
state.next_session.first_action = `目标active。本轮交付H07第七段·下之三（契约前置第6条：httpapi的八条项目文件端点，\`writeHTTPError\`新增0个case而410对外可达；\`httpapi.go\`只多一行注册；中心主张用「只删注册行→9 FAIL／1 PASS＋9个\`not_found\`信封」证伪）。上一段交付第5条（service的八个方法）。**先读\`docs/active/project-state/capability-status.md\`**——那是按能力写的交接快照（已实现／未实现／三个卡点／下一步三个选项各需什么授权），再读\`${REPORT}\`。正式继续时下一步是契约前置第7条（\`apps/web3/src/api/projectFiles.ts\`的zod schema、夹具与一条\`*-contract.test.mjs\`，编译真实TS并断言方法、URL、请求体与逐段\`encodeURIComponent\`），之后是登记扫描（07:14之前登记的行\`entry_id\`仍是\`NULL\`、既有目录在\`project_file_directories\`里没有行，真实包的既有内容因此仍不能按ID保存/移动/删除），再之后才是八条端点的运行时验收——那需要用户当轮明示才能起停共享栈与迁移共享开发库（那边仍是schema 39）。H04需用户当轮明示才开工。`;

const outText = JSON.stringify(state, null, 2).replace(/\n/g, '\r\n') + '\r\n';
const failed = results.filter((r) => !r.pass);
if (failed.length) {
  console.log(`REFUSING TO WRITE state.json — ${failed.length} failing assertion(s), first: ${failed[0].name} :: ${failed[0].detail}`);
  for (const f of failed.slice(1)) console.log(`  also failing: ${f.name} :: ${f.detail}`);
  fs.writeFileSync(E(REFUSED), JSON.stringify({ round: 'h07g7d', refused_at: hk(), assertions: results.length, failed: failed.length, results }, null, 2) + '\n');
  console.log(`assertions=${results.length} failed=${failed.length} refused_record=${REFUSED}`);
  process.exit(1);
}
fs.writeFileSync(E(stateRel), outText, 'utf8');

const backRaw = read(stateRel);
const back = JSON.parse(backRaw);
const reTask = back.tasks.find((t) => t.id === CARRIER);
check(backRaw === outText && JSON.stringify(back, null, 2).replace(/\n/g, '\r\n') + '\r\n' === backRaw,
  'state.json re-read from disk round-trips byte exactly', `chars=${backRaw.length}`);
check(back.checkpoint.id === CHECKPOINT && reTask.evidence.length === evidenceBefore + 2
  && reTask.related_files.length === relBefore + addedRel.length
  && back.repository.working_tree_fingerprint === 'sha256:' + sha256(Buffer.from(wlines.join('\n'), 'utf8'))
  && back.repository.status_porcelain.length === wlines.length && reTask.verification === 'partial',
  'the new state carries this segment and changed no acceptance status',
  `checkpoint=${back.checkpoint.id} evidence=${evidenceBefore}->${reTask.evidence.length} related=${relBefore}->${reTask.related_files.length} porcelain=${back.repository.status_porcelain.length} verification=${reTask.verification}`);
check(back.next_session.read_first.slice(0, 3).join(',') === [CAPABILITY, REPORT, RECORD].join(','),
  'the next session is pointed at the capability handoff first', `${back.next_session.read_first.slice(0, 3).join(' | ')}`);

const record = {
  round: 'h07g7d',
  scope: be.scope,
  timestamp: hk(),
  timezone: 'Asia/Hong_Kong',
  read_only_against_code_tree: 'no build, no test, no database open, no staging; the only writes are state.json, this record, and the gate log re-run inside this close',
  writes: [stateRel, RECORD, GATE_LOG],
  assertion_count: results.length,
  failed: results.filter((r) => !r.pass).length,
  assertions: results,
  fingerprints: {
    backend: { source_count: be.source_count, replayed: beKeys.length, delta: { added: added.length, changed: changed.length, removed: removed.length, declared_not_in_delta: declaredNotInDelta.length, not_declared: notDeclared.length } },
    frontend: { source_count: fe.source_count, this_round_files: fe.this_round_files.length },
  },
  gates_rerun_inside_close: {
    doc_anchors: { exit: gate.status, total: gateCounts[0], pass: gateCounts[1], fail: gateCounts[2], log: GATE_LOG },
    ledger: { exit: ledgerRun.status, total: ledgerCounts[0], pass: ledgerCounts[1], fail: ledgerCounts[2], rows: ledgerRows, unaccounted },
  },
  route_table: { all_registrations: allRoutes, project_file_registrations: pfRoutes, registration_line: 120 },
  absences_measured_now: { web3_client: 'apps/web3/src/api/projectFiles.ts', frontend_files_addressing_project_files: frontCallers.length },
  applied_migrations: { files: migFiles.length, gaps, constant_line: constLine + 1, constant: Number((storeGo[constLine] ?? '').match(/= (\d+)$/)?.[1] ?? NaN), touched_this_round: migNewer.length },
  shared_database: shared,
  documentation_chain: { stamp: STAMP, relay_documents: RELAY.length, contract_after_newest_code: !contractBefore, newest_code: hk(newestCode) },
  worktree: {
    head, branch, staged: staged.length, porcelain_now: wlines.length, registered_lines: registered.length,
    added: addedPaths.length, own: own.length, prior_segment_writes: priorWrites, foreign, gone,
    fingerprint: 'sha256:' + sha256(Buffer.from(wlines.join('\n'), 'utf8')),
  },
  state_written: {
    checkpoint: back.checkpoint.id, updated_at: back.checkpoint.updated_at, note_length: back.checkpoint.note.length,
    evidence: reTask.evidence.length, related_files: reTask.related_files.length,
    fingerprint: back.repository.working_tree_fingerprint.slice(0, 18) + '…', chars: backRaw.length,
    acceptance_unchanged: reTask.verification,
  },
  refusals: fs.existsSync(E(REFUSED)) ? { present: true, note: 'an earlier attempt refused; this record is the successful write' } : { present: false },
  // The worktree is measured before this record and state.json are written, so both land after the list they
  // are listed in. Named here rather than left for the next segment to discover as an unexplained addition.
  written_after_the_worktree_measurement: [stateRel, RECORD],
};
fs.writeFileSync(E(RECORD), JSON.stringify(record, null, 2) + '\n');

const fails2 = results.filter((r) => !r.pass);
for (const r of results) console.log(`${r.pass ? 'PASS' : 'FAIL'}  ${r.name} — ${r.detail}`);
console.log(`total=${results.length} pass=${results.length - fails2.length} fail=${fails2.length}`);
console.log(`assertions=${results.length} failed=${fails2.length} checkpoint=${back.checkpoint.id} evidence=${evidenceBefore}->${reTask.evidence.length} related=${relBefore}->${reTask.related_files.length} porcelain=${wlines.length} added=${addedPaths.length} own=${own.length} prior=${priorWrites.length} foreign=${foreign.length} gone=${gone.length}`);
process.exit(fails2.length === 0 ? 0 : 1);

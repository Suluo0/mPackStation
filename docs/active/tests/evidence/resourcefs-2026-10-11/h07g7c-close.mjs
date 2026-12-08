// H07 slice seven (contract 前置第 5 条 · the eight service project-file methods): the closing verifier.
//
// Nothing here inherits the ledger's conclusions. Every figure is re-opened from the tree and from the
// records on disk at the moment state.json is written: both fingerprint records replayed file by file, the
// ledger re-classified and each row's exit re-read from its own log, the counts re-counted out of the logs,
// the documentation gate re-executed rather than quoted, the ten applied migrations compared against records
// written *before* this round, the shared development database stat-ed and compared against the previous
// segment's own closing record, and the worktree diffed path by path against the list state.json registers.
// One write, and it refuses if any assertion below fails.
//
//   cd /d/workIn/mPackStation && node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7c-close.mjs
import crypto from 'node:crypto';
import { execFileSync, spawnSync } from 'node:child_process';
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

const DECLARED = [
  'apps/server/internal/service/project_file_service.go',
  'apps/server/internal/service/project_file_service_test.go',
  'apps/server/internal/store/project_file_service_ports_test.go',
  'apps/server/internal/store/project_file_journal.go',
  'apps/server/internal/store/project_file_identity.go',
];
const DECLARED_POSIX = DECLARED.map((f) => f.replace(/\\/g, '/'));
// The fingerprint records key their paths with `path.relative` against the repo root, which on this machine
// means backslashes (both records say so in their own `key_style` field). Looking those keys up with a
// forward-slash path yields `undefined` for every probe, and a comparison between two `undefined`s silently
// "passes" while a `.filter` between them silently reports everything as new. The first version of this script
// did exactly that and refused for the wrong reason; the delta below is measured in the records' own key space.
const BK = (p) => p.replace(/\//g, '\\');
const DECLARED_BK = DECLARED.map(BK);
const SVC = 'apps/server/internal/service/project_file_service.go';
const JRN = 'apps/server/internal/store/project_file_journal.go';
const IDN = 'apps/server/internal/store/project_file_identity.go';
const STAMP = '2026-10-11 11:25:05';
const REPORT = 'docs/active/project-state/history/2026-10-11-h07-service-project-file-methods-session-summary.md';
const DOCS = ['docs/active/api/project-files.md', 'docs/active/architecture/resourcefs-agent-playbook.md',
  'docs/active/issues/backend-project-filesystem-progress.md', 'docs/active/project-state/HANDOFF.md', REPORT];
const CONTRACT = 'docs/active/api/project-files.md';
const RELAY = DOCS.filter((f) => f !== CONTRACT);
// Five paths the *previous* segment wrote after it had already registered its own worktree, so they show up
// as additions here without being this segment's work. Named one by one rather than absorbed by a prefix rule.
const PRIOR_SEGMENT_WRITES = [
  `${ev}/h07g7b-doc-close-disclosure.mjs`,
  `${ev}/h07g7b-post-checkpoint-verification.json`,
  `${ev}/h07g7b-post-close-addendum-console.txt`,
  `${ev}/h07g7b-post-close-addendum.json`,
  `${ev}/h07g7b-post-close-addendum.mjs`,
];

const inv = fs.readdirSync(E(ev)).filter((f) => f.startsWith('h07g7c-'));
const listOf = (ext) => inv.filter((f) => f.endsWith(ext)).sort();
const before = { txt: listOf('.txt').length, mjs: listOf('.mjs').length, json: listOf('.json').length };

// ------------------------------------------------------------------- fingerprints, re-opened file by file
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
    let buf;
    try { buf = fs.readFileSync(abs); } catch { missing.push(key); continue; }
    if (upper(buf) !== rec.source_hashes[key]) differ.push(key);
  }
  let live = dirs.flatMap(walk);
  if (base) live = live.filter((f) => !f.endsWith('.tsbuildinfo'));
  return { rec, count: Object.keys(rec.source_hashes).length, missing, differ, live: live.length, rel };
}
const be = replayRecord(`${ev}/h07g7c-backend-verification.json`, null, ['modules/resourcefs', 'third_party/regexp2', 'apps/server']);
const fe = replayRecord(`${ev}/h07g7c-frontend-verification.json`, 'apps/web3', ['apps/web3']);
check(be.missing.length === 0 && be.differ.length === 0, 'backend fingerprint record re-verifies file by file',
  `paths=${be.count} missing=${be.missing.length} hash_mismatches=${be.differ.length}`);
check(fe.missing.length === 0 && fe.differ.length === 0, 'frontend fingerprint record re-verifies file by file',
  `paths=${fe.count} missing=${fe.missing.length} hash_mismatches=${fe.differ.length}`);
check(be.live === be.count, 'backend tree still selects the same number of files', `live=${be.live} recorded=${be.count}`);
check(fe.live === fe.count, 'frontend tree still selects the same number of files', `live=${fe.live} recorded=${fe.count}`);

// The delta against the previous segment must be exactly the five declared files, recomputed here from the
// two records rather than read out of the newer one's self-report.
const heldDeclared = DECLARED_BK.filter((f) => f in be.rec.source_hashes);
const prior = jread(`${ev}/h07g7b-backend-verification.json`);
const dAdded = DECLARED_BK.filter((f) => !(f in prior.source_hashes));
const dChanged = DECLARED_BK.filter((f) => f in prior.source_hashes && prior.source_hashes[f] !== be.rec.source_hashes[f]);
const unexplained = Object.keys(be.rec.source_hashes)
  .filter((k) => !DECLARED_BK.includes(k) && prior.source_hashes[k] !== be.rec.source_hashes[k])
  .concat(Object.keys(prior.source_hashes).filter((k) => !(k in be.rec.source_hashes)));
const priorHeld = DECLARED_BK.filter((f) => f in prior.source_hashes);
check(heldDeclared.length === 5 && priorHeld.length === 2 && DECLARED_POSIX.filter((f) => f in prior.source_hashes).length === 0,
  'the five declared files are keyed in the records the way the records say they are, so the delta counts hits rather than misses',
  `held_in_new=${heldDeclared.length} held_in_previous=${priorHeld.length} forward_slash_hits=${DECLARED_POSIX.filter((f) => f in prior.source_hashes).length} key_style=${be.rec.key_style}`);
check(dAdded.length === 3 && dChanged.length === 2 && unexplained.length === 0,
  'backend delta vs the previous segment is exactly the five declared files', `added=${dAdded.length} changed=${dChanged.length} unexplained=${unexplained.length}`);
const fePrior = jread(`${ev}/h07g7b-frontend-verification.json`);
const feDelta = Object.keys(fe.rec.source_hashes).filter((k) => fePrior.source_hashes[k] !== fe.rec.source_hashes[k]).length;
check(feDelta === 0 && fe.rec.source_count === fePrior.source_count, 'frontend untouched against the previous segment record',
  `differing=${feDelta} count=${fe.rec.source_count}`);

// Long-baseline leftovers must each trace to a NAMED earlier round that both declared the file and really
// holds its hash. Candidate set: every backend fingerprint record in either evidence directory except this
// round's own — including the previous segment's, which this round's five files are not allowed to borrow.
const h02d = jread('docs/active/tests/evidence/resourcefs-2026-10-10/h02d-icon-bytes-backend-verification.json');
const earlierRounds = ['resourcefs-2026-10-10', 'resourcefs-2026-10-11']
  .flatMap((d) => fs.readdirSync(E('docs/active/tests/evidence/' + d))
    .filter((f) => f.endsWith('-backend-verification.json') && !f.startsWith('h07g7c-'))
    .map((f) => ({ name: d + '/' + f, rec: jread('docs/active/tests/evidence/' + d + '/' + f) })))
  .map((r) => ({
    name: r.name.split('/').pop().replace('-backend-verification.json', ''),
    hit: (rel) => (r.rec.this_round_files || []).includes(rel) && Object.prototype.hasOwnProperty.call(r.rec.source_hashes, rel),
  }));
const leftovers = Object.keys(be.rec.source_hashes).filter((k) => !DECLARED_BK.includes(k) && k in h02d.source_hashes && h02d.source_hashes[k] !== be.rec.source_hashes[k]);
const leftoversAdded = Object.keys(be.rec.source_hashes).filter((k) => !DECLARED_BK.includes(k) && !(k in h02d.source_hashes));
const attribution = {};
for (const f of [...leftovers, ...leftoversAdded]) attribution[f] = earlierRounds.filter((r) => r.hit(f)).map((r) => r.name);
const unattributed = Object.keys(attribution).filter((f) => attribution[f].length === 0);
check(unattributed.length === 0 && be.rec.fingerprints.vs_h02d.unattributed === 0,
  'long-baseline leftovers each resolve to a named earlier round that both declared the file and holds its hash',
  `changed_leftovers=${leftovers.length} added_leftovers=${leftoversAdded.length} total=${Object.keys(attribution).length} candidate_records=${earlierRounds.length} unattributed=${unattributed.length}${unattributed.length ? ' :: ' + unattributed.slice(0, 5).join(',') : ''}`);

// No new dependency: the module manifests still hash to what the previous segment recorded. The two
// expected `go.sum` files are measured as absent rather than assumed present — both non-server modules
// resolve their requires through local `replace` paths, so they carry no sums at all.
const DEPMAN = ['apps/server/go.mod', 'apps/server/go.sum', 'modules/resourcefs/go.mod', 'third_party/regexp2/go.mod'];
const depAbsent = ['modules/resourcefs/go.sum', 'third_party/regexp2/go.sum'].filter((f) => !fs.existsSync(E(f)));
const depAbsentKeyed = depAbsent.filter((f) => BK(f) in be.rec.source_hashes);
const depDrift = DEPMAN.filter((f) => prior.source_hashes[BK(f)] !== undefined && upper(fs.readFileSync(E(f))) !== prior.source_hashes[BK(f)]);
const depUnheld = DEPMAN.filter((f) => prior.source_hashes[BK(f)] === undefined);
check(depDrift.length === 0 && depUnheld.length === 0 && depAbsent.length === 2 && depAbsentKeyed.length === 0,
  'the four Go module manifests that exist are byte-identical to the previous segment record, and the two absent go.sum files are absent from the tree and from the records',
  `existing=${DEPMAN.length} drifted=${depDrift.length} unheld=${depUnheld.length} absent_go_sum=${depAbsent.length} absent_yet_keyed=${depAbsentKeyed.length}`);

// ------------------------------------------------------------------------- ledger: re-classify from disk
const led = jread(`${ev}/h07g7c-gates-summary.json`);
const rows = led.rows;
const gates = rows.filter((r) => r.kind === 'command');
const snaps = rows.filter((r) => r.kind === 'snapshot');
const kept = rows.filter((r) => r.kind === 'preserved');
const asRows = rows.filter((r) => r.kind === 'assertions');
check(rows.length === 30 && gates.length === 20 && snaps.length === 3 && kept.length === 4 && asRows.length === 3,
  'ledger still classifies 30 rows as 20 gates + 3 snapshots + 4 kept failures + 3 assertions',
  `rows=${rows.length} gates=${gates.length} snapshots=${snaps.length} preserved=${kept.length} assertions=${asRows.length}`);
check(gates.every((r) => r.exit === 0), 'all twenty pass/fail gates carry exit=0 in their own log',
  `nonzero=${gates.filter((r) => r.exit !== 0).length}`);
// Three of the four preserved failures exited non-zero; the fourth (the first migration parser) exited 0 and
// was still wrong, which is the whole reason it is kept. The check states that asymmetry instead of hiding it.
check(kept.filter((r) => r.exit !== 0).length === 3 && kept.filter((r) => r.exit === 0).map((r) => r.log).join() === 'h07g7c-migration-continuity-defective-first-parser.txt',
  'the four kept failures are three non-zero exits plus the exit-0-but-wrong snapshot parser',
  `exits=${kept.map((r) => r.exit).join('/')}`);
const missingLogs = rows.filter((r) => r.log && !fs.existsSync(E(ev + '/' + r.log)));
check(missingLogs.length === 0, 'every logged row names a file that is on disk', `missing=${missingLogs.length}`);
const drift = rows.filter((r) => r.log).map((r) => ({ name: r.name, ledger: r.exit, log: lastExit(read(ev + '/' + r.log)) })).filter((x) => x.ledger !== x.log);
check(drift.length === 0, 'each row exit re-read from its log matches the ledger', `drifted=${drift.length}`);
// The close's own two outputs are claimed here, or the second run of this script would flag the log the first
// run wrote as unclaimed — the same flaw the ledger assembler had, and it is fixed the same way: the exclusion
// table, not the rule.
const claimed = new Set(rows.map((r) => r.log).filter(Boolean)
  .concat(led.extra_logs_not_ledger_rows, led.written_after_a_run_begins).map((e) => e.split(' ')[0])
  .concat(['h07g7c-close-console.txt', 'h07g7c-doc-anchors-inside-close.txt', 'h07g7c-close-first-attempt-refused.txt']));
const unclaimed = listOf('.txt').filter((f) => !claimed.has(f));
check(unclaimed.length === 0, 'no h07g7c text log is unclaimed by the ledger or the close', `unclaimed=${unclaimed.join(',') || 'none'}`);

// Counts out of the logs themselves.
const countIn = (rel, re) => (read(rel).match(re) || []).length;
const storePass = countIn(ev + '/h07g7c-store-focus.txt', /^--- PASS/gm);
const storeFail = countIn(ev + '/h07g7c-store-focus.txt', /^--- FAIL/gm);
const svcPass = countIn(ev + '/h07g7c-service-focus.txt', /^--- PASS/gm);
const svcFail = countIn(ev + '/h07g7c-service-focus.txt', /^--- FAIL/gm);
const NEWCASES = ['TestListProjectFilesIsOneBoundedLevelWithStoredIdentities', 'TestProjectFileMetadataAndBytesAddressOneEntry',
  'TestCreateProjectFileEntryShapes', 'TestSaveProjectFileReplacesBytesAndJudgesEveryConflict',
  'TestMoveProjectFileCarriesIdentityAndSeparatesItsConflicts', 'TestDeleteProjectFileRemovesBytesAndRetiresTheIdentity',
  'TestListProjectFileChangesPollsTheSequenceAndCountsBacklog', 'TestProjectFileFailureTableNamesEveryDocumentedRow'];
const newCasesPass = NEWCASES.filter((n) => new RegExp('^--- PASS: ' + n, 'm').test(read(ev + '/h07g7c-service-focus.txt'))).length;
const beOk = countIn(ev + '/h07g7c-backend.txt', /^ok\s/gm);
const beFail = countIn(ev + '/h07g7c-backend.txt', /^FAIL/gm);
const webPass = Number((read(ev + '/h07g7c-web3-suite.txt').match(/ℹ pass (\d+)/) || [])[1]);
const webFail = Number((read(ev + '/h07g7c-web3-suite.txt').match(/ℹ fail (\d+)/) || [])[1]);
const modOk = countIn(ev + '/h07g7c-module-tests.txt', /^ok/gm);
const natOk = countIn(ev + '/h07g7c-native.txt', /^ok/gm);
const migLine = read(ev + '/h07g7c-migration-continuity.txt');
const constVal = Number((migLine.match(/const=(\d+)/) || [])[1]);
const migCount = Number((migLine.match(/migration_files=(\d+)/) || [])[1]);
const migAdded = Number((migLine.match(/this_round_added_migrations=(\d+)/) || [])[1]);
check(storePass === 5 && storeFail === 0 && svcPass === 14 && svcFail === 0 && newCasesPass === 8,
  'the eight contract cases plus the five store support cases passed inside their own logs',
  `store_pass=${storePass}/${storeFail} service_pass=${svcPass}/${svcFail} named_new_cases=${newCasesPass}`);
check(beOk === 13 && beFail === 0 && modOk === 2 && natOk === 4 && webPass === 130 && webFail === 0,
  'full-package, module, native and web3 counts re-read from their logs', `backend_ok=${beOk}/${beFail} module=${modOk} native=${natOk} web3=${webPass}/${webFail}`);
check(constVal === 44 && migCount === 44 && migAdded === 0, 'schema 44, 44 migration files, none added this round',
  `const=${constVal} files=${migCount} added=${migAdded}`);

// The code anchors the eight methods are documented by, re-measured in the tree right now.
const lineOf = (rel, re) => { const l = read(rel).split(/\r?\n/).map((s, i) => [i + 1, s]).find(([, s]) => re.test(s)); return l ? l[0] : -1; };
const ANCHORS = [[SVC, /func \(a \*API\) ListProjectFiles\(/, 194], [SVC, /func \(a \*API\) GetProjectFile\(/, 258],
  [SVC, /func \(a \*API\) ReadProjectFileContent\(/, 273], [SVC, /func \(a \*API\) CreateProjectFile\(/, 309],
  [SVC, /func \(a \*API\) SaveProjectFile\(/, 434], [SVC, /func \(a \*API\) MoveProjectFile\(/, 481],
  [SVC, /func \(a \*API\) DeleteProjectFile\(/, 569], [SVC, /func \(a \*API\) ListProjectFileChanges\(/, 620],
  [SVC, /func \(a \*API\) projectFileEntry\(/, 170], [SVC, /Status: 410/, 988],
  [JRN, /func \(j \*ProjectFileJournal\) UnfinishedPathsOn\(/, 131], [IDN, /func \(r \*Repository\) ProjectFileDirectoryByOrigin\(/, 209]];
const anchorDrift = ANCHORS.filter(([rel, re, want]) => lineOf(rel, re) !== want);
check(anchorDrift.length === 0, 'the eight methods, the ordered 404/410 judgement and the 410 construction still sit on the lines the documents cite',
  `anchors=${ANCHORS.length} drifted=${anchorDrift.length}${anchorDrift.length ? ' :: ' + anchorDrift.map(([r, , w]) => `${path.basename(r)} want ${w} got ${lineOf(r, ANCHORS.find((a) => a[0] === r)[1])}`).join(', ') : ''}`);

// The documentation gate is re-executed here, not quoted from its earlier log.
const gateScript = E(ev + '/h07g7c-doc-anchors.mjs');
const gate = spawnSync(process.execPath, [gateScript], { cwd: root, encoding: 'utf8', maxBuffer: 1 << 28 });
const gateOut = `${gate.stdout ?? ''}${gate.stderr ?? ''}`;
fs.writeFileSync(E(ev + '/h07g7c-doc-anchors-inside-close.txt'), gateOut.replace(/\r/g, '') + `exit=${gate.status}\n`);
const gt = gateOut.match(/total=(\d+) pass=(\d+) fail=(\d+)/) || [];
check(gate.status === 0 && Number(gt[1]) === 79 && Number(gt[3]) === 0, 'documentation-truth gate re-run inside the close',
  `exit=${gate.status} total=${gt[1]} pass=${gt[2]} fail=${gt[3]}`);

// ------------------------------------------------------------------ what does not exist, measured now
const httpapiGo = walk('apps/server/internal/httpapi').filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'));
const httpLiteral = httpapiGo.filter((f) => read(f).includes('project-files'));
const httpSymbol = httpapiGo.filter((f) => read(f).includes('ProjectFile'));
const routesAll = httpapiGo.reduce((n, f) => n + countIn(f, /mux\.HandleFunc/g), 0);
const routesPF = httpapiGo.reduce((n, f) => n + (read(f).match(/mux\.HandleFunc\([^)]*project-files/g) || []).length, 0);
const errLines = countIn('apps/server/internal/httpapi/httpapi.go', /ErrProjectFile/g);
const domErrLine = lineOf('apps/server/internal/httpapi/httpapi.go', /var de \*DomainError|errors\.As\(err, &de\)/);
const switchLine = lineOf('apps/server/internal/httpapi/httpapi.go', /switch \{/);
check(!fs.existsSync(E('apps/server/internal/httpapi/routes_project_files.go')) && !fs.existsSync(E('apps/web3/src/api/projectFiles.ts'))
  && httpLiteral.length === 0 && httpSymbol.length === 0 && routesAll === 137 && routesPF === 0 && errLines === 0,
  'precondition 6 and 7 are still unwritten: no handler file, no web3 client, no project-files route, no sentinel case in the transport layer',
  `routes_handler=${fs.existsSync(E('apps/server/internal/httpapi/routes_project_files.go'))} web3_client=${fs.existsSync(E('apps/web3/src/api/projectFiles.ts'))} literal_files=${httpLiteral.length} symbol_files=${httpSymbol.length} routes=${routesAll} project_files_routes=${routesPF} ErrProjectFile_lines=${errLines}`);
check(domErrLine > 0 && switchLine > 0 && domErrLine < switchLine,
  'the DomainError branch is still the first thing writeHTTPError consults, which is why no case was added to the switch',
  `domain_error_line=${domErrLine} switch_line=${switchLine}`);

// 「零调用者」 is false now, so the close measures the opposite: one caller each, and it is the service file.
const prodGo = ['apps/server', 'modules/resourcefs'].flatMap(walk).filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'));
const PORTS = ['ProjectFileEntryByID', 'ProjectFileGoneByEntryID', 'RegisterProjectFileDirectory', 'ProjectFileDirectoryByOrigin', 'ProjectFileIdentitiesByPaths'];
const callerMap = {};
for (const p of PORTS) callerMap[p] = prodGo.filter((f) => f !== SVC && f !== IDN && read(f).includes(p));
const singleCaller = PORTS.filter((p) => callerMap[p].length === 0).length;
const insertSites = prodGo.filter((f) => read(f).includes('INSERT INTO project_file_directories')).length;
const indexedSites = prodGo.filter((f) => read(f).includes("'indexed'")).length;
const goneSvc = countIn(SVC, /"project_file_gone"/g);
const goneHTTP = httpapiGo.reduce((n, f) => n + countIn(f, /"project_file_gone"/g), 0);
check(singleCaller === PORTS.length && insertSites === 1 && indexedSites === 0 && goneSvc >= 1 && goneHTTP === 0,
  'each of the five ports has exactly one production caller (the service file), the directory table has one write site, no change row claims indexed, and 410 is built in service but emitted by no handler',
  `ports=${PORTS.length} single_caller=${singleCaller} insert_sites=${insertSites} indexed_sites=${indexedSites} 410_service=${goneSvc} 410_httpapi=${goneHTTP}`);

// ------------------------------------------------------------- applied migrations, compared to older records
const migDir = 'apps/server/internal/store/migrations';
const migFiles = fs.readdirSync(E(migDir)).filter((f) => /^00(?:3[5-9]|4[0-4])_.*\.sql$/.test(f)).sort();
const asMap = (obj, upperKeys) => Object.fromEntries(Object.entries(obj).map(([k, v]) => [(upperKeys ? k.replace(/\\/g, '/') : k), v.toUpperCase()]));
const g7b = jread(`${ev}/h07g7b-backend-verification.json`);
const earlierRecords = [
  { name: 'h07f close', map: asMap(jread(ev + '/h07f-storage-post-checkpoint-verification.json').applied_migrations.hashes, false) },
  { name: 'h07f fingerprint', map: asMap(jread(ev + '/h07f-storage-backend-verification.json').source_hashes, true) },
  { name: 'h07g7a fingerprint', map: asMap(jread(ev + '/h07g7a-backend-verification.json').source_hashes, true) },
  { name: 'h07g7b fingerprint', map: asMap(g7b.source_hashes, true) },
];
let driftMig = 0;
const migHashes = {}; const migHeldBy = {};
for (const f of migFiles) {
  const rel = `${migDir}/${f}`;
  const h = upper(fs.readFileSync(E(rel)));
  migHashes[f] = h;
  const holders = earlierRecords.filter((r) => r.map[f] !== undefined || r.map[rel] !== undefined);
  const mismatched = holders.filter((r) => (r.map[f] !== undefined ? r.map[f] : r.map[rel]) !== h);
  migHeldBy[f] = { records: holders.map((r) => r.name), mismatched: mismatched.map((r) => r.name) };
  if (holders.length === 0 || mismatched.length > 0) driftMig++;
}
const mtimeMs = (f) => fs.statSync(E(path.join(migDir, f))).mtimeMs;
const when44 = mtimeMs('0044_project_file_delete_entry_identity.sql');
const newestMig = Math.max(...migFiles.map(mtimeMs));
const lastCodeMs = Math.max(...DECLARED.map((f) => fs.statSync(E(f)).mtimeMs));
check(migFiles.length === 10 && driftMig === 0, 'the ten applied migrations (0035—0044) match every earlier record that holds them and none is unheld',
  `files=${migFiles.length} drifted=${driftMig} min_records_holding_one=${Math.min(...Object.values(migHeldBy).map((h) => h.records.length))}`);
check(when44 < lastCodeMs && newestMig < lastCodeMs, 'this round touched no migration file: the newest migration predates the newest code file',
  `mtime_0044_utc=${new Date(when44).toISOString()} newest_migration_utc=${new Date(newestMig).toISOString()} newest_code_utc=${new Date(lastCodeMs).toISOString()}`);

// Code landing times: the ledger quotes them, so they are re-measured, and no code file may be newer than the
// first green gate capture the ledger records.
const measured = {};
for (const f of DECLARED) measured[f] = hk(fs.statSync(E(f)).mtimeMs);
const ledgerLanding = led.code_landing;
const landingDrift = DECLARED.filter((f) => !ledgerLanding.includes(`${measured[f]} ${path.basename(f)}`));
check(landingDrift.length === 0, 'each code landing minute in the ledger is the file mtime measured now',
  `mismatched=${landingDrift.map((f) => `${path.basename(f)}=${measured[f]}`).join(',') || 'none'}`);
const firstGreen = Math.min(...gates.filter((r) => r.captured).map((r) => hkMs(r.captured)));
const afterGates = DECLARED.filter((f) => fs.statSync(E(f)).mtimeMs > firstGreen);
check(afterGates.length === 0, 'no code file was touched after the first green gate the ledger records',
  `first_green_capture=${hk(firstGreen)} late=${afterGates.length}`);
// What the red actually is: a reproduction taken out of a temporary copy of the tree *after* the
// implementation had already landed, so its capture time is later than the code. The test-first evidence is
// the ordering of the two files on disk, not the moment the red log was written. The first version of this
// script asserted the opposite (red before newest code) and refused on its own false claim.
const redRow = kept.find((r) => r.log === 'h07g7c-service-red.txt');
const TESTF = 'apps/server/internal/service/project_file_service_test.go';
const testMs = fs.statSync(E(TESTF)).mtimeMs, implMs = fs.statSync(E(SVC)).mtimeMs;
check(testMs < implMs && hkMs(redRow.captured) > lastCodeMs,
  'the test file predates the implementation it drove, while the preserved red is a reproduction captured after that implementation landed',
  `test_mtime=${hk(testMs)} impl_mtime=${hk(implMs)} red_capture=${redRow.captured} newest_code=${hk(lastCodeMs)}`);

// The shared development database: still only stat-ed, still the bytes the previous segment left.
const sharedDb = path.join(process.env.TEMP || '', 'mpack-data', 'mpackstation.db');
let shared;
try {
  const st = fs.statSync(sharedDb);
  const w = fs.statSync(sharedDb + '-wal');
  shared = { path: sharedDb, size: st.size, mtime: st.mtime.toISOString(), wal_size: w.size, wal_mtime: w.mtime.toISOString(), opened: false, migrated: false, written: false };
} catch (e) { shared = { path: sharedDb, error: String(e.code || e) }; }
const ps = jread(ev + '/h07g7b-post-checkpoint-verification.json').shared_database;
check(shared.size === ps.size && shared.mtime === ps.mtime, 'shared development database unchanged since the previous segment (stat only, never opened)',
  `size=${shared.size} mtime=${shared.mtime} recorded_before=${ps.size}/${ps.mtime}`);

// ------------------------------------------------------------------------ the document chain, two ways
const docMtimes = {};
for (const f of DOCS) docMtimes[f] = hk(fs.statSync(E(f)).mtimeMs);
const beforeStamp = RELAY.filter((f) => hkMs(docMtimes[f]) < hkMs(STAMP));
check(beforeStamp.length === 0, 'the four relay documents are all newer than the declared clock reading',
  `stamp=${STAMP} oldest=${RELAY.map((f) => docMtimes[f]).sort()[0]}`);
check(hkMs(docMtimes[CONTRACT]) > lastCodeMs, 'the API contract is newer than the code it describes',
  `contract_mtime=${docMtimes[CONTRACT]} newest_code=${hk(lastCodeMs)}`);
const gateRunMs = fs.statSync(E(ev + '/h07g7c-doc-anchors.txt')).mtimeMs;
const docsAfterGate = DOCS.filter((f) => fs.statSync(E(f)).mtimeMs > gateRunMs);
check(docsAfterGate.length === 0, 'no live document was edited after the documentation gate last read them',
  `gate_log_mtime=${hk(gateRunMs)} later_docs=${docsAfterGate.length}`);

// The ledger arithmetic has to be stated inside THIS round's window of each document, and the corrected
// execution model must not reappear there. HANDOFF and the progress doc still carry older segments whose
//「一道一道分开跑」 was true for them, so a whole-file includes() would prove nothing either way.
const ARITH = ['30行＝27行', '30 行＝27 行'];
const BANNED = ['一道一道', '不是一份电池'];
// A corrected claim is allowed to *name* the sentence it corrects — that is how the retraction is auditable —
// so the phrase is only a failure when it appears in a sentence that does not retract it.
const RETRACT = ['不再成立', '作废', '那句', '推翻', '已被本段', '前几轮'];
function staleClaims(text) {
  return text.split(/[。；\n]/).filter((s) => BANNED.some((b) => s.includes(b)) && !RETRACT.some((r) => s.includes(r)));
}
function windows(name, text) {
  const L = text.split(/\r?\n/);
  if (name === 'handoff') {
    const a = L.findIndex((l) => l.startsWith('## 当前实施会话'));
    const b = L.findIndex((l, i) => i > a && l.startsWith('## '));
    return [{ where: 'top section', text: L.slice(a, b < 0 ? L.length : b).join('\n') }];
  }
  if (name === 'progress') {
    const w = [];
    for (const [i, l] of L.entries()) if (l.startsWith('- 2026-10-11 11:25:05') || l.startsWith('**门禁与脚本自己的毛病。**')) w.push({ where: `line ${i + 1}`, text: l });
    return w;
  }
  if (name === 'playbook') { const l = L.find((x) => x.startsWith('**2026-10-11 实施状态（第七段·下之二')); return [{ where: 'this-round paragraph', text: l || '' }]; }
  return [{ where: 'whole report', text }];
}
const arith = [['progress', DOCS[2]], ['playbook', DOCS[1]], ['handoff', DOCS[3]], ['report', REPORT]].map(([name, rel]) => {
  const w = windows(name, read(rel));
  const stale = w.flatMap((x) => staleClaims(x.text).map((s) => `${x.where}: ${s.trim().slice(0, 60)}`));
  return { name, windows: w.length, present: w.some((x) => ARITH.some((a) => x.text.includes(a))), retracted_named_claims: w.filter((x) => BANNED.some((b) => x.text.includes(b))).map((x) => x.where), stale };
});
check(arith.every((r) => r.present && r.stale.length === 0),
  'each document states the ledger arithmetic inside its own this-round window, and where the superseded execution model is still named it is named inside a retraction',
  arith.map((r) => `${r.name}(windows=${r.windows},arith=${r.present},retracted=${r.retracted_named_claims.join('|') || 'none'},stale=${r.stale.length})`).join(' '));

function unresolvedLinks(rel) {
  const text = read(rel); const dir = path.posix.dirname(rel); const out = [];
  for (const m of text.matchAll(/\]\((?!https?:)([^)\s#]+)(?:#[^)\s]*)?\)/g)) {
    const target = path.posix.normalize(path.posix.join(dir, m[1]));
    if (!fs.existsSync(E(target))) out.push(m[1]);
  }
  return out;
}
const newDocLinks = unresolvedLinks(REPORT);
check(newDocLinks.length === 0, 'every relative link this segment wrote resolves', `unresolved=${newDocLinks.join(',') || 'none'}`);

// -------------------------------------------------------------------------- worktree discipline
const pathOf = (l) => { const body = l.slice(3); const arrow = body.lastIndexOf(' -> '); return arrow === -1 ? body : body.slice(arrow + 4); };
function porcelain() {
  return execFileSync('git', ['status', '--porcelain', '-uall'], { cwd: root, encoding: 'utf8', maxBuffer: 1 << 28 })
    .split(/\r?\n/).filter((l) => l.length > 0);
}
const head = execFileSync('git', ['rev-parse', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
const branch = execFileSync('git', ['rev-parse', '--abbrev-ref', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
const staged = execFileSync('git', ['diff', '--cached', '--name-only'], { cwd: root, encoding: 'utf8' }).split(/\r?\n/).filter(Boolean);
const wlines = porcelain();
const newFp = fpFrom(wlines);
check(staged.length === 0 && head === 'e683b07db64bce838964451e31f8267a0db4f3db' && branch === 'DEV_2610-WK2', 'worktree discipline holds',
  `staged=${staged.length} head=${head.slice(0, 7)} branch=${branch}`);

const batt = Object.fromEntries(read(ev + '/h07g7c-worktree.txt').split(/\r?\n/).filter((l) => l.includes('=')).map((l) => [l.split('=')[0], l.split('=')[1]]));
const batteryCount = Number(batt.porcelain_uall);
const grewBy = wlines.length - batteryCount;

// ---------------------------------------------------------------------------- state.json, one write
const stateRel = 'docs/active/project-state/state.json';
const stateText = fs.readFileSync(E(stateRel), 'utf8');
check(JSON.stringify(JSON.parse(stateText), null, 2).replace(/\n/g, '\r\n') + '\r\n' === stateText,
  'state.json round-trips byte exactly under its declared format', `chars=${stateText.length}`);
const state = JSON.parse(stateText);
check(state.repository.working_tree_fingerprint === fpFrom(state.repository.status_porcelain),
  'the previously registered worktree fingerprint is reproducible from the registered porcelain list',
  `registered=${state.repository.working_tree_fingerprint.slice(0, 18)} porcelain_lines=${state.repository.status_porcelain.length}`);

const registered = new Set(state.repository.status_porcelain.map(pathOf));
const nowPaths = wlines.map(pathOf);
const added = nowPaths.filter((p) => !registered.has(p));
const gone = [...registered].filter((p) => !new Set(nowPaths).has(p));
const ownRound = (p) => p.includes('h07g7c') || DECLARED_POSIX.includes(p) || DOCS.includes(p);
const priorWrites = added.filter((p) => PRIOR_SEGMENT_WRITES.includes(p));
const foreign = added.filter((p) => !ownRound(p) && !PRIOR_SEGMENT_WRITES.includes(p));
check(foreign.length === 0 && gone.length === 0 && priorWrites.length === PRIOR_SEGMENT_WRITES.length,
  'every path added since the registered snapshot belongs to this segment or is a named prior-segment write, and none disappeared',
  `porcelain=${wlines.length} registered=${registered.size} added=${added.length} own_segment=${added.length - foreign.length - priorWrites.length} prior_segment_writes=${priorWrites.length} foreign=${foreign.length} gone=${gone.length}${foreign.length ? ' :: ' + foreign.slice(0, 6).join(',') : ''}`);
// The moving counts are measured and recorded, not pinned: this very script adds files while it runs, so the
// first version pinning `added === 52` was an assertion the act of satisfying it kept breaking. What is fixed
// and falsifiable is the registered list it is diffed against and the arithmetic of the diff itself.
check(registered.size === 3196 && new Set(nowPaths).size === wlines.length && wlines.length === registered.size + added.length && priorWrites.length === PRIOR_SEGMENT_WRITES.length,
  'the worktree delta is measured against the 3196 lines state.json registers, with no duplicate paths and nothing disappearing',
  `registered=${registered.size} distinct_now=${new Set(nowPaths).length} now=${wlines.length} added=${added.length} own_segment=${added.length - foreign.length - priorWrites.length} prior=${priorWrites.length} foreign=${foreign.length} gone=${gone.length} battery_snapshot=${batteryCount} grew_by=${grewBy}`);

const structOld = '当前代码 schema 44（0044为本段新增，实测0001—0044连续无缺号；H07第七段·下之一把CurrentSchemaVersion由43推到44）';
const structNew = '当前代码 schema 44（0044为上一段新增，实测0001—0044连续无缺号；H07第七段·下之二未新增任何migration，service的八个方法只读既有表）';
check(state.repository.structure.includes(structOld) && !state.repository.structure.includes(structNew),
  'the structure sentence this write corrects is still the registered one', `old=${state.repository.structure.includes(structOld)} new=${state.repository.structure.includes(structNew)}`);

const task = state.tasks.find((t) => t.id === 'task-9e6b402b');
const evidenceBefore = task.evidence.length;
const relBefore = task.related_files.length;
check(task.verification === 'partial', 'the carrier task stays partial, this write promotes no acceptance status',
  `verification=${JSON.stringify(task.verification)} evidence_before=${evidenceBefore}`);

const claimBackend = `H07第七段·下之二（契约前置第5条：service八个项目文件方法）的后端门禁。命令门禁由一份电池脚本\`h07g7c-gates.mjs\`一次跑完，但电池把每道门禁当作独立进程spawn、各写一份以 lone \`exit=N\` 结尾的日志，台账\`h07g7c-gates-summary.mjs\`仍逐份日志重读汇编：30行＝27行带日志的命令（20道pass/fail全部exit=0＝电池的19道＋文档门禁那道绿、3行快照、4行保留的失败原件）＋3行按已落盘记录求值的断言；电池23行\`unexpected_failures=0\`，其中22行落盘实测\`10:39:19→10:43:51\`，第23行是迁移连续性快照（首版解析器原件10:44:37留存，10:45:25重跑覆盖）。定向：store 5条\`--- PASS\`／0 FAIL（\`h07g7c-store-focus.txt\`），service \`-run ProjectFile\` 14条\`--- PASS\`／0 FAIL（新8条按名字逐个核到、既有同族6条）。整包无缓存 store 33.455s／service 60.758s／httpapi 17.794s，后端\`go test -count=1 -p 1 ./...\`13个包ok／FAIL 0，\`go build\`/\`go vet\`/\`gofmt -l\`（本轮5个Go文件）皆空输出，独立模块\`GOWORK=off\`2包ok＋vet空，两个Go模块\`go mod verify\`皆all modules verified，vendored原生匹配器4包ok＋vet空。文档门禁\`h07g7c-doc-anchors.mjs\`79条锚点全绿（79/79/0），钉住八个方法所在行（\`:194/:258/:273/:309/:434/:481/:569/:620\`）、有序判据\`projectFileEntry\` \`:170\`、410构造\`:988\`、\`UnfinishedPathsOn\` \`:131\`、\`ProjectFileDirectoryByOrigin\` \`:209\`，并把上一段那句「端口零调用者」反过来钉成「每个端口恰好一个生产调用者＝服务文件」。test-first的红在仓库临时拷贝里复现（\`h07g7c-service-red.txt\` exit=1、[build failed]、10行含undefined其中4行\`undefined:\`），仓库未被改动、临时目录已删；但落盘次序按mtime实测只支持service那一半先写测试（10:21:53早于10:22:28），store那半边journal.go 09:48:49早于其测试09:50:53、identity.go 09:51:03晚于测试，本轮没有store侧的红日志。源码指纹后端2394个文件：相对\`h07g7b\`（2391）新增3＋改动2＝恰好本轮声明的5个文件，未声明与未落delta皆空；相对长程基线\`h02d-icon-bytes\`（2367）新增27＋改动9、2358个逐字节未变，31条遗留逐条归属到具名轮次（认领者必须自己持有该路径哈希）、归属不了0条。\`-race\`本机不可用（cgo缺gcc），本轮不声称竞态证据。`;
const claimFrontend = 'H07第七段·下之二的前端证据：本段一行未改`apps/web3`，三道前端门禁只证明「service多了八个方法之后，未改动的前端仍全部通过」——契约测试130/130（`node --test`，文件清单由脚本自己列）、`tsc --noEmit`空输出、`tsc -b`空输出、`vite build`成功（3687模块、5.68s）。源码指纹前端233个文件相对上一段`h07g7b`与长程基线`h02d-icon-bytes`的改动／新增／移除全为0。契约前置第7条（`src/api/projectFiles.ts`的zod schema、夹具与一条`*-contract.test.mjs`）仍未动，本段不声称任何前端行为变化。';
const claimArtifact = 'H07第七段·下之二的代码产出：新增`apps/server/internal/service/project_file_service.go`（1018行：八个契约方法、`projectBinding`/`boundProjectFiles`/`Close`的磁盘生命周期、有序判据`projectFileEntry`、翻译表`projectFileFailure`与六个必须由宿主查清事实的助手，410构造在`:988`）、`project_file_service_test.go`（795行、8条契约用例）、`apps/server/internal/store/project_file_service_ports_test.go`（197行、5条用例）；改`project_file_journal.go`（新增导出的`UnfinishedPathsOn`、`ProjectFileChangeRecord.CreatedAt`、序列SELECT补`c.created_at`）与`project_file_identity.go`（`ProjectFileEntryRecord.Size`、`ProjectFileDirectoryByOrigin`）。**没有新增migration**，schema仍44、0001—0044连续无缺号、本轮新增0条，十个已应用迁移逐文件与更早的记录比对漂移0。八个方法每个都经`openBoundProject`取得并关闭项目，哨兵一律翻译成`*service.DomainError{Status,Code,Message,Details}`——`DomainError`仍是`writeHTTPError`里大switch之前的第一分支（实测`:249`早于`:259`），所以本轮确实没有往switch里加case。410由此变成「service侧已构造、传输层仍未发射」：`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`此刻仍不存在，httpapi生产`.go`里`project-files`字面量0个文件、`ProjectFile`符号0个文件、`mux.HandleFunc`共137条而含`project-files`的0条。';
// The three claims below are single-quoted strings full of backticks, so they cannot use template literals.
// {{token}} placeholders are filled from measurements taken above — a claim quoting a number has to get the
// number from the run that measured it, not from the hand that wrote the sentence.
const VARS = {
  test_mtime: hk(testMs), impl_mtime: hk(implMs), red_capture: redRow.captured, newest_code: hk(lastCodeMs),
  porcelain_now: wlines.length, registered_lines: registered.size, added_n: added.length, gone_n: gone.length,
  own_n: added.length - foreign.length - priorWrites.length, prior_n: priorWrites.length, foreign_n: foreign.length,
  battery_lines: batteryCount, battery_capture: (snaps.find((r) => r.log === 'h07g7c-worktree.txt') || {}).captured, grew_by: grewBy,
};
const fill = (s) => s.replace(/\{\{(\w+)\}\}/g, (_, k) => {
  if (!(k in VARS) || VARS[k] === undefined) throw new Error(`claim template references unknown or unmeasured token {{${k}}}`);
  return String(VARS[k]);
});
const claimClose = fill('H07第七段·下之二的收尾核验（本条就是它写的记录）：`state.json`按原格式回写——CRLF、两空格缩进、逐字节往返一致，回写前断言旧工作树指纹确实等于对旧`status_porcelain`按`\n`连接求出的哈希。逐项重测而不是继承台账结论：两份源码指纹记录里2394＋233个路径逐个重新打开求哈希（缺失0、不一致0）且按记录自己声明的选取规则当场重算文件数相等；相对上一段的delta仍是新增3＋改动2、解释不了0条；31条长程遗留逐条归属到具名轮次、归属不了0条；树上存在的四个Go模块manifest（`apps/server/go.mod`与`go.sum`、`modules/resourcefs/go.mod`、`third_party/regexp2/go.mod`）与上一段记录逐字节相同，独立模块与被替换进来的regexp2两份`go.sum`实测既不在树上也不在两份指纹记录里（它们的require全走本地`replace`路径），本轮未新增依赖。台账30行重新分类仍是20／3／4／3，每行exit从各自日志里重新读出且与台账一致，盘上`h07g7c-*.txt`无一无人认领；保留的四行里三行非零退出、第四行是「exit=0却测错」的迁移解析器，这条不对称写进断言而不是抹平。计数从日志本身重数（store 5／service 14且新8条按名字逐个`--- PASS`、后端13包ok／FAIL 0、模块2包、原生4包、web3 130/130、迁移`const=44`与本轮新增0条）。文档门禁在这里重新执行一遍（exit=0、79/79/0，日志`h07g7c-doc-anchors-inside-close.txt`）而不是引用它的旧日志，并当场断言没有一份活文档晚于门禁那一次读取。八个方法与两处判据/端口所在行在树里重新定位，12条锚点漂移0。「不存在」的那一侧也重新测：handler文件与web3客户端仍不在树上、`project-files`字面量0文件、`ProjectFile`符号0文件、137条路由里0条、`ErrProjectFile`0行、`DomainError`分支仍早于switch。十个已应用迁移只与**更早**的记录比（`h07f`收尾自带的哈希＋`h07f`/`h07g7a`/`h07g7b`三份源码指纹记录），每份都被至少一条持有、漂移0，且0044与全部迁移的mtime都早于本轮最新代码文件——本轮没碰迁移。共享开发库此刻size与mtime与上一段记录一致（仍只`stat`，未打开、未迁移、未写）。代码落盘分钟逐个等于文件真实mtime且没有任何代码文件晚于第一道绿门禁。测试先行的两件事分开钉：测试文件{{test_mtime}}早于它驱动的实现{{impl_mtime}}，而盘上那道红是实现在{{impl_mtime}}落盘**之后**从仓库临时拷贝里删掉实现复现出来的（捕获时刻{{red_capture}}，晚于本轮最新代码文件{{newest_code}}）——「红早于代码」这句话是假的，本记录的断言不这么写。文档链按两种时刻分别衡量：四份接力文档晚于本段声明的时钟读数11:25:05，API契约晚于本轮最后一个代码落盘时刻。台账算术（30行＝27行）在四份文档各自本段那一段里都被重新找到，且这些窗口里都不再出现已被本段推翻的「一道一道分开跑」——那是前几轮的真话，写在它们自己那一段里不动。工作树纪律：staged 0、HEAD`e683b07`与分支`DEV_2610-WK2`未变；porcelain `-uall`现在{{porcelain_now}}行，相对`state.json`登记的那{{registered_lines}}行清单新增{{added_n}}条、消失{{gone_n}}条、无重复路径，其中{{own_n}}条属于本段（3个新Go、本轮报告、`h07g7c`前缀的证据与本脚本自己写的文件），另{{prior_n}}条是上一段收尾在自己登记之后又落盘的写（逐条点名，不靠前缀放过），外人写进来的{{foreign_n}}条；相对电池{{battery_capture}}那次快照的{{battery_lines}}行净增{{grew_by}}行，全是本段文档链、台账与收尾自己写的文件。这三个数不在文档里预告，由本脚本按盘算出并写进这里与那份记录，而登记侧的{{registered_lines}}行是唯一钉住的常数——本脚本每跑一遍就会改变前面这几个数，钉它们等于钉一个自己会挪的靶。本脚本第一遍在「盘上`.txt`无一无人认领」这条上打红——台账汇编脚本没把自己那份`.txt`列进排除表，于是第二次跑把自己的输出说成无人认领（原件`h07g7c-gates-summary-selfcheck-caught-own-output.txt`），改的是排除表而不是那条纪律；这是本轮第6处脚本自身的毛病。收尾脚本自己第一遍也打红，六条红的断言全是它自己的毛病而不是这一轮的账目错：三条把指纹记录的键空间当正斜杠来查（两份记录自己的`key_style`就写着反斜杠，于是delta报成「新增5改动0」、五个Go模块manifest报成「无人持有」、本轮那3个新Go被当成需要归属的遗留）；一条把「红早于代码」写成本记录的断言——实现{{impl_mtime}}落盘、红{{red_capture}}是从临时拷贝里复现的，那句在当时就是假话，拒绝写盘是对的；一条把文档里「用引号点名并被同一句推翻」的旧说法当成违规（判据改成：那句话必须在同一句里带着推翻它的词）；一条把`added===52`钉死，钉住的却是本脚本自己每跑一遍就会改写的文件数，于是改成钉`state.json`登记的那{{registered_lines}}行与差集的算术。第一遍的红只有console留在盘上（`h07g7c-close-first-attempt-refused.txt`），它拒写的那份JSON被第二遍覆盖（这份记录里的`refusals`就是覆盖后的样子：它只说最后一次拒写），第二遍只剩一条红——以为独立模块有一份`go.sum`，实测`modules/resourcefs/go.sum`与`third_party/regexp2/go.sum`都不在树上也不在指纹记录里。两遍改的全是检查与那句假主张，没有放松任何一条纪律，本轮脚本自身的毛病登记到第8处。本记录对代码树只读：不构建、不测试、不开库、不staged，写出的只有state.json、本记录与门禁在这里重跑的那份日志。这一段没有把任何任务的验收状态改成通过，载体任务仍是`partial`。');

task.evidence.push(
  { type: 'validation', level: 'observed', claim: claimBackend, source: ev + '/h07g7c-gates-summary.json' },
  { type: 'validation', level: 'observed', claim: claimFrontend, source: ev + '/h07g7c-frontend-verification.json' },
  { type: 'artifact', level: 'observed', claim: claimArtifact, source: SVC },
  { type: 'validation', level: 'observed', claim: claimClose, source: ev + '/h07g7c-post-checkpoint-verification.json' },
);
const relNew = DECLARED_POSIX.concat(DOCS).concat([ev + '/h07g7c-gates-summary.json', ev + '/h07g7c-doc-anchors.mjs',
  ev + '/h07g7c-gates.mjs', ev + '/h07g7c-gates-summary.mjs', ev + '/h07g7c-source-fingerprint.mjs', ev + '/h07g7c-close.mjs']);
const addedRel = relNew.filter((f) => !task.related_files.includes(f));
task.related_files.push(...addedRel);
const nowIso = new Date().toISOString();
task.updated_at = nowIso;

state.checkpoint.id = 'cp-2026-10-11-h07-service-project-file-methods';
state.checkpoint.updated_at = nowIso;
state.checkpoint.context_completeness = 'partial';
state.checkpoint.note = 'H07第七段·下之二落地的是契约「实现本契约所需的改动」第5条：service的八个项目文件方法，以及那句「把`resourcefs`与store的哨兵翻译成`*service.DomainError{Status,Code,Message,Details}`，用`DomainError`而不是往`writeHTTPError`的大switch里加八个case」。第6、7条一个字没动。新增`apps/server/internal/service/project_file_service.go`（1018行）：八个方法按契约顺序落在`:194/:258/:273/:309/:434/:481/:569/:620`，磁盘只经`projectBinding`(`:116`)→`boundProjectFiles`(`:149`)→`Close`(`:144`)，`GetProjectFile`与`ListProjectFileChanges`不开句柄因为它们不摸磁盘。**这一段的全部设计是判据的次序**：404还是410由`projectFileEntry`(`:170`)按顺序回答，先读活条目(`:174`)、读不到才读tombstone(`:181`)，反了就把一个还活着的条目报成已消失；410的`DomainError`在`:988`。翻译表`projectFileFailure`(`:836`)只翻不需要额外事实的哨兵，`ErrPath`与`ErrConflict`两族必须由宿主查清后回答，靠`parentState`(`:722`)、`occupation`(`:708`)、`pendingOn`(`:697`)、`replayWrite`(`:671`)、`writeFailure`(`:748`)、`moveFailure`(`:792`)六个助手。service要的事实store当时没有，所以给store补了`ProjectFileEntryRecord.Size`、`ProjectFileChangeRecord.CreatedAt`与两个端口`ProjectFileJournal.UnfinishedPathsOn`(`:131`)、`Repository.ProjectFileDirectoryByOrigin`(`:209`)；**这两处插入推了行号，于是本轮付了「引用钉原文」的代价**：一次性改掉12个键29处引用、再改契约里5处已成假话的主张。**「端口零调用者」这句话从本段起作废**：五个端口各有唯一一个生产调用者就是服务文件，门禁因此把断言反过来钉，目录表INSERT仍只有1处、`indexed`生产写入点0处。410的定性从上一段「存储侧已到、传输层未到」推进为「**service侧已到、传输层未到**」：`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`都不在树上，httpapi生产`.go`里`project-files`字面量0个文件、`ProjectFile`符号0个文件、137条`mux.HandleFunc`里含`project-files`的0条、`writeHTTPError`里`ErrProjectFile`0行，而`DomainError`仍是那个大switch之前的第一分支（`:249`早于`:259`），所以确实没有新增case。**没有新增migration**，schema仍44、0001—0044连续无缺号、十个已应用迁移与更早记录逐文件比对漂移0、mtime全部早于本轮代码。门禁：一份电池脚本23行（19道exit=0＋3行快照＋1行预期的红，`unexpected_failures=0`）＋文档门禁的绿与它自己两遍红，台账30行＝20道exit=0＋3行快照＋4行保留的失败原件＋3行按已落盘记录求值的断言；store定向5条PASS、service定向14条PASS（新8＋既有同族6）、整包store 33.455s／service 60.758s／httpapi 17.794s、后端13包ok／FAIL 0、模块2包ok、原生4包ok、两个`go mod verify`皆all modules verified、web3 130/130与`tsc --noEmit`/`tsc -b`/`vite build`(3687模块、5.68s)（本段一行前端未动）。test-first的红在仓库临时拷贝里复现（exit=1、[build failed]、4行`undefined:`），但mtime只支持service那一半先写测试，store那半边`journal.go`早于其测试且本轮没有store侧的红——按实登记，不写成统一的测试先行叙事。本轮登记8处脚本自身的毛病，全部改检查或改那句写错的主张、不放松任何断言：第6处是台账汇编的首版自检没排除自己那份`.txt`，第二次跑把自己的输出报成无人认领（原件留在盘上）；第7处是收尾脚本第一遍的六条红，六条全是它自己的毛病而不是这一轮的账目错——三份指纹记录的键空间是反斜杠却被按正斜杠查（delta因此报成「新增5改动0」、`go.mod`报成无人持有、本轮3个新Go被当成待归属的遗留），「红早于代码」被写成了断言（实现10:22:28落盘之后红才在10:39:19从临时拷贝里复现，那句在当时就是假话，拒写是对的），文档里用引号点名并被同一句推翻的旧说法被当成违规（判据改为那句话必须带着推翻它的词），`added===52`被钉死而钉住的正是本脚本每跑一遍就会改写的文件数（改成钉登记的3196行与差集算术）；第8处是它第二遍以为独立模块有一份`go.sum`，实测两份`go.sum`都不在树上。第一遍那份拒写记录被第二遍覆盖，只有它的console留在盘上，按疏失登记。源码指纹后端2394（相对`h07g7b`新增3＋改动2恰好本轮5个文件；相对`h02d`新增27＋改动9、2358个未变、31条遗留全部归属具名轮次、归属不了0条）、前端233（相对两份基线0/0/0）。`-race`本机不可用（cgo缺gcc），本段不声称竞态证据。共享运行库仍只`stat`（size与mtime与上一段记录一致）、那边仍是schema 39、0040—0044未在那里应用；本段未起停`scripts/dev.ps1`/`dev-stop.ps1`、未触碰`%TEMP%\\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这一段由存储与服务回归＋文档门禁证明，不由任何运行时行为证明；Linux/macOS同样没有证据，`directory.go`的递归与保留名、链接位置语义仍只有Windows/NTFS背景。无提交或推送、未编辑任何已应用迁移、未新增依赖（树上存在的四个Go模块manifest逐字节同上一段；独立模块与被替换进来的regexp2没有`go.sum`，实测既不在树上也不在指纹记录里）、未reset/clean或广泛stage他人既有改动，`pack-44a01868d84cd1248352802b`与原导入备份保留。下一步顺序：第6条（`routes_project_files.go`＋带引号64位小写指纹的`If-Match`/`ETag`＋`Cache-Control: private, no-store`＋把四个写入方法多回的`reused`注进响应体）→第7条（`apps/web3/src/api/projectFiles.ts`的zod与契约测试）→登记扫描须先于真实包验收完成（07:14之前登记的行`entry_id`仍是`NULL`、`project_file_directories`在共享运行库里根本还不存在）。H07第七段·下之二不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01、H02四段、H03与H07前六段各自验收仍pending，H04需用户当轮明示才开工。';

state.repository.working_tree_fingerprint = newFp;
state.repository.status_porcelain = wlines;
state.repository.staged_paths = [];
state.repository.structure = state.repository.structure.replace(structOld, structNew);
state.next_session.recommended_item = 'task-9e6b402b';
if (!state.next_session.read_first.includes(REPORT)) {
  const i = state.next_session.read_first.findIndex((f) => f.endsWith('backend-project-filesystem-progress.md'));
  state.next_session.read_first.splice(i + 1, 0, REPORT, ev + '/h07g7c-gates-summary.json', ev + '/h07g7c-post-checkpoint-verification.json');
}

const failure = results.find((r) => !r.pass);
if (failure) {
  console.log('REFUSING TO WRITE state.json — first failing assertion: ' + failure.name + ' :: ' + failure.detail);
  fs.writeFileSync(E(ev + '/h07g7c-post-checkpoint-verification-refused.json'),
    JSON.stringify({ timestamp: hk(), failed_first: failure, assertions: results }, null, 2) + '\n');
  process.exit(1);
}

const outText = JSON.stringify(state, null, 2).replace(/\n/g, '\r\n') + '\r\n';
fs.writeFileSync(E(stateRel), outText, 'utf8');
const backRaw = fs.readFileSync(E(stateRel), 'utf8');
const back = JSON.parse(backRaw);
const reTask = back.tasks.find((t) => t.id === 'task-9e6b402b');
check(backRaw === outText && JSON.stringify(JSON.parse(backRaw), null, 2).replace(/\n/g, '\r\n') + '\r\n' === backRaw,
  'state.json re-read from disk round-trips byte exactly', `chars=${backRaw.length}`);
check(back.checkpoint.id === 'cp-2026-10-11-h07-service-project-file-methods' && reTask.evidence.length === evidenceBefore + 4
  && reTask.related_files.length === relBefore + addedRel.length && back.repository.working_tree_fingerprint === newFp
  && back.repository.status_porcelain.length === wlines.length && back.repository.staged_paths.length === 0
  && !back.repository.structure.includes(structOld) && back.repository.structure.includes(structNew)
  && back.next_session.read_first.includes(REPORT),
  'the new state carries this segment', `checkpoint=${back.checkpoint.id} evidence=${evidenceBefore}->${reTask.evidence.length} related=${relBefore}->${reTask.related_files.length} porcelain=${wlines.length}`);
check(fpFrom(back.repository.status_porcelain) === back.repository.working_tree_fingerprint,
  'the newly written fingerprint is reproducible from the newly registered porcelain list', 'same function, same data');

const failed = results.filter((r) => !r.pass);
const record = {
  round: 'h07g7c',
  scope: 'closing verification for H07 slice seven (contract 前置第 5 条): eight service project-file methods, the DomainError translation layer, four store facts and two store ports',
  timestamp: hk(),
  timezone: 'Asia/Hong_Kong',
  read_only_against_code_tree: true,
  writes: [stateRel, ev + '/h07g7c-post-checkpoint-verification.json', ev + '/h07g7c-doc-anchors-inside-close.txt'],
  assertion_count: results.length,
  failed: failed.length,
  assertions: results,
  evidence_inventory_before_this_record: before,
  ledger: { total_rows: rows.length, gates: gates.length, snapshots: snaps.length, kept_failures: kept.length, assertions: asRows.length, capture_window: led.log_capture_window, battery_window: led.battery_window },
  fingerprints: {
    backend: { key_style: be.rec.key_style, declared_paths_held_as_keys: heldDeclared.length, declared_keys_held_by_previous_record: priorHeld.length, added_keys: dAdded, changed_keys: dChanged, paths: be.count, missing: be.missing.length, hash_mismatches: be.differ.length, live_selection: be.live, delta_added: dAdded.length, delta_changed: dChanged.length, unexplained: unexplained.length, long_baseline_changed_leftovers: leftovers.length, long_baseline_added_leftovers: leftoversAdded.length, long_baseline_candidate_records: earlierRounds.length, long_baseline_unattributed: unattributed.length, long_baseline_attribution: attribution },
    frontend: { paths: fe.count, missing: fe.missing.length, hash_mismatches: fe.differ.length, live_selection: fe.live, delta_vs_previous_segment: feDelta },
    module_manifests: { files: DEPMAN, drift: depDrift.length, unheld: depUnheld.length, absent_go_sum: depAbsent, absent_yet_keyed: depAbsentKeyed.length },
  },
  doc_gate_rerun: { exit: gate.status, total: Number(gt[1]), pass: Number(gt[2]), fail: Number(gt[3]), log: 'h07g7c-doc-anchors-inside-close.txt' },
  focused_counts: {
    store_support_ports: { pass: storePass, fail: storeFail },
    service_project_file_family: { pass: svcPass, fail: svcFail, named_new_cases: newCasesPass },
    backend_packages_ok: beOk, backend_fail: beFail, module_packages_ok: modOk, native_packages_ok: natOk, web3_pass: webPass, web3_fail: webFail,
    schema_constant: constVal, migration_files: migCount, migrations_added_this_round: migAdded,
  },
  code_anchors: ANCHORS.map(([rel, re, want]) => ({ file: path.basename(rel), line: want, measured: lineOf(rel, re) })),
  absences_measured_now: {
    routes_project_files_go: fs.existsSync(E('apps/server/internal/httpapi/routes_project_files.go')),
    web3_projectFiles_ts: fs.existsSync(E('apps/web3/src/api/projectFiles.ts')),
    httpapi_prod_go_files: httpapiGo.length, httpapi_files_mentioning_project_files: httpLiteral.length,
    httpapi_files_with_ProjectFile_symbol: httpSymbol.length, mux_routes_total: routesAll, project_files_routes: routesPF,
    ErrProjectFile_lines_in_httpapi: errLines, domain_error_branch_line: domErrLine, big_switch_line: switchLine,
  },
  port_callers_measured_now: { ports: PORTS, extra_callers_outside_service_and_definition: Object.fromEntries(PORTS.map((p) => [p, callerMap[p].length])), directory_insert_sites: insertSites, indexed_writer_sites: indexedSites, project_file_gone_in_service: goneSvc, project_file_gone_in_httpapi: goneHTTP },
  applied_migrations: { files: migFiles.length, hash_drift: driftMig, held_by: migHeldBy, hashes: migHashes, mtime_0044_utc: new Date(when44).toISOString(), newest_migration_utc: new Date(newestMig).toISOString(), newest_code_utc: new Date(lastCodeMs).toISOString() },
  code_landing_measured: measured, code_landing_in_ledger: ledgerLanding,
  first_green_gate_capture: hk(firstGreen), test_first_red_capture: redRow.captured,
  test_first_ordering: { test_file: TESTF, test_mtime: hk(testMs), impl_file: SVC, impl_mtime: hk(implMs),
    red_captured_after_the_implementation_landed: hkMs(redRow.captured) > lastCodeMs,
    note: 'the preserved red is a reproduction taken from a temporary copy of the tree, so its capture time is later than the code by design' },
  refusals: (() => {
    const p = ev + '/h07g7c-post-checkpoint-verification-refused.json';
    const c = ev + '/h07g7c-close-first-attempt-refused.txt';
    const out = { first_attempt_console_on_disk: fs.existsSync(E(c)), first_attempt_console: c,
      note: 'the refusal record at this path is overwritten by each attempt, so it holds the LAST refusal (the assumed go.sum), not the first six; the first pass survives only as its console. Registered as a slip rather than smoothed over.' };
    if (fs.existsSync(E(p))) {
      const r = jread(p);
      out.latest_refusal = { timestamp: r.timestamp, assertions: r.assertions.length,
        failing: r.assertions.filter((a) => !a.pass).length, failing_names: r.assertions.filter((a) => !a.pass).map((a) => `${a.name} :: ${a.detail}`) };
    }
    return out;
  })(),
  shared_database: shared,
  documentation_chain: { declared_stamp: STAMP, doc_mtimes: docMtimes, relay_documents: RELAY, contract_document: { path: CONTRACT, measured_mtime: docMtimes[CONTRACT], measured_after: hk(lastCodeMs) }, gate_log_mtime: hk(gateRunMs), documents_newer_than_the_gate_read_them: docsAfterGate, ledger_arithmetic: arith, report_unresolved_links: newDocLinks },
  worktree: { staged: staged.length, porcelain_lines: wlines.length, head, branch, battery_snapshot_lines: batteryCount, grew_since_battery: grewBy, added_since_registered: added.length, own_segment: added.length - foreign.length - priorWrites.length, prior_segment_writes: priorWrites, foreign_added: foreign, disappeared: gone, added_paths: added, path_extractor: 'fixed-width two-character status column; a rename arrow resolves to its right-hand path' },
  state_written: { checkpoint: back.checkpoint.id, updated_at: back.checkpoint.updated_at, note_length: back.checkpoint.note.length, evidence: reTask.evidence.length, related_files: reTask.related_files.length, fingerprint: back.repository.working_tree_fingerprint.slice(0, 18) + '…', chars: backRaw.length },
};
fs.writeFileSync(E(ev + '/h07g7c-post-checkpoint-verification.json'), JSON.stringify(record, null, 2) + '\n');
console.log(`assertions=${results.length} failed=${failed.length} checkpoint=${back.checkpoint.id} evidence=${evidenceBefore}->${reTask.evidence.length} related=${relBefore}->${reTask.related_files.length} porcelain=${wlines.length} added=${added.length} own=${added.length - foreign.length - priorWrites.length} prior=${priorWrites.length} foreign=${foreign.length} gone=${gone.length} grew_since_battery=${grewBy}`);
process.exit(failed.length === 0 ? 0 : 1);

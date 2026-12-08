// H07 slice seven (contract half): the closing verification. Read-only against the code tree — it builds
// nothing, tests nothing, opens no database and stages nothing. It re-measures each claim this segment
// made instead of inheriting the ledger's conclusions, then performs one format-preserving write of
// docs/active/project-state/state.json and writes its own record plus the documentation gate's re-run log.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7b-close.mjs
//
// One-shot by design: the checkpoint id, the repository.structure sentence and the registered porcelain
// list are all asserted before they are changed, so a second run refuses to write instead of rewriting an
// already-corrected sentence.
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

const results = [];
const check = (cond, name, detail) => results.push({ pass: !!cond, name, detail });
const sha256 = (buf) => crypto.createHash('sha256').update(buf).digest('hex');
const upper = (buf) => sha256(buf).toUpperCase();
const fpFrom = (lines) => 'sha256:' + sha256(Buffer.from(lines.join('\n'), 'utf8'));

const DECLARED = [
  'apps\\server\\internal\\store\\migrations\\0044_project_file_delete_entry_identity.sql',
  'apps\\server\\internal\\store\\project_file_delete_identity_test.go',
  'apps\\server\\internal\\store\\project_file_delete.go',
  'apps\\server\\internal\\store\\project_file_identity.go',
  'apps\\server\\internal\\store\\store.go',
];
const DECLARED_POSIX = DECLARED.map((f) => f.replace(/\\/g, '/'));
const CODE_MTIMES = {
  'apps/server/internal/store/store.go': '2026-10-11 08:41:38',
  'apps/server/internal/store/migrations/0044_project_file_delete_entry_identity.sql': '2026-10-11 08:41:55',
  'apps/server/internal/store/project_file_delete.go': '2026-10-11 08:41:55',
  'apps/server/internal/store/project_file_identity.go': '2026-10-11 08:42:12',
  'apps/server/internal/store/project_file_delete_identity_test.go': '2026-10-11 08:42:31',
};

// ------------------------------------------------------------------- evidence inventory, measured first
const inv = fs.readdirSync(E(ev)).filter((f) => f.startsWith('h07g7b-'));
const listOf = (ext) => inv.filter((f) => f.endsWith(ext)).sort();
const before = { txt: listOf('.txt').length, mjs: listOf('.mjs').length, json: listOf('.json').length };

// --------------------------------------------------------- source fingerprints: re-open, re-hash, re-select
const prune = new Set(['node_modules', 'dist', '.git', '.vite', 'coverage', '.turbo', '.next', 'build']);
function walk(dir) {
  const out = [];
  for (const entry of fs.readdirSync(E(dir), { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (!prune.has(entry.name)) out.push(...walk(path.posix.join(dir, entry.name)));
      continue;
    }
    if (entry.isFile()) out.push(dir + '/' + entry.name);
  }
  return out;
}
function replayRecord(rel, base, dirs) {
  const rec = jread(rel);
  const missing = [];
  const differ = [];
  for (const key of Object.keys(rec.source_hashes)) {
    const rel2 = key.replace(/\\/g, '/');
    const abs = base ? path.join(E(base), rel2) : E(rel2);
    let buf;
    try { buf = fs.readFileSync(abs); } catch { missing.push(key); continue; }
    if (upper(buf) !== rec.source_hashes[key]) differ.push(key);
  }
  let live = dirs.flatMap(walk);
  if (base) live = live.filter((f) => !f.endsWith('.tsbuildinfo'));
  const liveKeys = live.map((f) => (base ? path.posix.relative(base, f) : f).replace(/\//g, '\\'));
  return { rec, count: Object.keys(rec.source_hashes).length, missing, differ, live: liveKeys.length, rel };
}
const be = replayRecord(ev + '/h07g7b-backend-verification.json', null, ['modules/resourcefs', 'third_party/regexp2', 'apps/server']);
const fe = replayRecord(ev + '/h07g7b-frontend-verification.json', 'apps/web3', ['apps/web3']);
check(be.missing.length === 0 && be.differ.length === 0, 'backend fingerprint record re-verifies file by file', `paths=${be.count} missing=${be.missing.length} hash_mismatches=${be.differ.length}`);
check(fe.missing.length === 0 && fe.differ.length === 0, 'frontend fingerprint record re-verifies file by file', `paths=${fe.count} missing=${fe.missing.length} hash_mismatches=${fe.differ.length}`);
check(be.live === be.count, 'backend tree still selects the same number of files', `live=${be.live} recorded=${be.count}`);
check(fe.live === fe.count, 'frontend tree still selects the same number of files', `live=${fe.live} recorded=${fe.count}`);

// The delta against the segment-seven-upper record must be exactly the five declared files.
const prior = jread(ev + '/h07g7a-backend-verification.json');
const dAdded = DECLARED.filter((f) => !(f in prior.source_hashes));
const dChanged = DECLARED.filter((f) => f in prior.source_hashes && prior.source_hashes[f] !== be.rec.source_hashes[f]);
const unexplained = Object.keys(be.rec.source_hashes)
  .filter((k) => !DECLARED.includes(k) && prior.source_hashes[k] !== be.rec.source_hashes[k])
  .concat(Object.keys(prior.source_hashes).filter((k) => !(k in be.rec.source_hashes)));
check(dAdded.length === 2 && dChanged.length === 3 && unexplained.length === 0,
  'backend delta vs the previous segment is exactly the five declared files', `added=${dAdded.length} changed=${dChanged.length} unexplained=${unexplained.length}`);
const fePrior = jread(ev + '/h07g7a-frontend-verification.json');
const feDelta = Object.keys(fe.rec.source_hashes).filter((k) => fePrior.source_hashes[k] !== fe.rec.source_hashes[k]).length;
check(feDelta === 0 && fe.rec.source_count === fePrior.source_count, 'frontend untouched against the previous segment record', `differing=${feDelta} count=${fe.rec.source_count}`);

// The long-baseline leftovers must each trace to a NAMED earlier round that both declared the file and
// actually holds its hash. The fingerprint record labels them with the generic string 'a prior H07 round
// record' and derived that from five records in one directory; here the candidate set is every backend
// fingerprint record in either evidence directory except this round's own, and a round only gets credit if
// its own source_hashes contains the path it is claimed to have changed.
const h02d = jread('docs/active/tests/evidence/resourcefs-2026-10-10/h02d-icon-bytes-backend-verification.json');
const earlierRounds = ['resourcefs-2026-10-10', 'resourcefs-2026-10-11']
  .flatMap((d) => fs.readdirSync(E('docs/active/tests/evidence/' + d))
    .filter((f) => f.endsWith('-backend-verification.json') && !f.startsWith('h07g7b-'))
    .map((f) => ({ name: d + '/' + f, rec: jread('docs/active/tests/evidence/' + d + '/' + f) })))
  .map((r) => ({
    name: r.name.split('/').pop().replace('-backend-verification.json', ''),
    hit: (rel) => (r.rec.this_round_files || []).includes(rel) && Object.prototype.hasOwnProperty.call(r.rec.source_hashes, rel),
  }));
const leftovers = Object.keys(be.rec.source_hashes).filter((k) => !DECLARED.includes(k) && k in h02d.source_hashes && h02d.source_hashes[k] !== be.rec.source_hashes[k]);
const leftoversAdded = Object.keys(be.rec.source_hashes).filter((k) => !DECLARED.includes(k) && !(k in h02d.source_hashes));
const attribution = {};
for (const f of [...leftovers, ...leftoversAdded]) attribution[f] = earlierRounds.filter((r) => r.hit(f)).map((r) => r.name);
const unattributed = Object.keys(attribution).filter((f) => attribution[f].length === 0);
check(unattributed.length === 0 && be.rec.fingerprints.vs_h02d.unattributed === 0,
  'long-baseline leftovers each resolve to a named earlier round that both declared the file and holds its hash',
  `changed_leftovers=${leftovers.length} added_leftovers=${leftoversAdded.length} candidate_records=${earlierRounds.length} unattributed=${unattributed.length}${unattributed.length ? ' :: ' + unattributed.slice(0, 5).join(',') : ''}`);

// ------------------------------------------------------------------------------ ledger: re-classify from disk
const led = jread(ev + '/h07g7b-gates-summary.json');
const rows = led.rows;
const gates = rows.filter((r) => r.kind === 'command');
const snaps = rows.filter((r) => r.kind === 'snapshot');
const kept = rows.filter((r) => r.kind === 'preserved');
const asRows = rows.filter((r) => r.kind === 'assertions');
check(rows.length === 25 && gates.length === 16 && snaps.length === 2 && kept.length === 4 && asRows.length === 3,
  'ledger still classifies 25 rows as 16 gates + 2 snapshots + 4 kept failures + 3 assertions',
  `rows=${rows.length} gates=${gates.length} snapshots=${snaps.length} preserved=${kept.length} assertions=${asRows.length}`);
check(gates.every((r) => r.exit === 0), 'all sixteen pass/fail gates carry exit=0 in their own log', `nonzero=${gates.filter((r) => r.exit !== 0).length}`);
check(kept.every((r) => typeof r.exit === 'number' && r.exit !== 0), 'the four kept failures carry their real nonzero exits', `exits=${kept.map((r) => r.exit).join('/')}`);
const missingLogs = rows.filter((r) => r.log && !fs.existsSync(E(ev + '/' + r.log)));
check(missingLogs.length === 0, 'every logged row names a file that is on disk', `missing=${missingLogs.length}`);
// Re-read each log and confirm the exit marker the ledger claims is still what the file says — measured the
// same way the ledger measures it: the marker is the last line that is only `exit=N`, not the first `exit=`
// to appear anywhere, since a preserved failure log can quote a passing run inside its own assertion detail.
const lastExit = (text) => { const all = [...text.matchAll(/^exit=(-?\d+)[ \t]*$/gm)]; return all.length ? Number(all[all.length - 1][1]) : null; };
const drift = rows.filter((r) => r.log).map((r) => ({ name: r.name, ledger: r.exit, log: lastExit(read(ev + '/' + r.log)) })).filter((x) => x.ledger !== x.log);
check(drift.length === 0, 'each row exit re-read from its log matches the ledger', `drifted=${drift.length}${drift.length ? ' :: ' + drift.map((d) => d.name + '=' + d.ledger + '/' + d.log).slice(0, 3).join(',') : ''}`);
const claimed = new Set(rows.map((r) => r.log).filter(Boolean)
  .concat(['h07g7b-gates-summary.txt', 'h07g7b-fingerprint-console.txt', 'h07g7b-close-console.txt', 'h07g7b-doc-anchors-inside-close.txt']));
const unclaimed = listOf('.txt').filter((f) => !claimed.has(f));
check(unclaimed.length === 0, 'no text log in this round is unclaimed by the ledger or the close', `unclaimed=${unclaimed.join(',') || 'none'}`);

// Counts come out of the logs themselves, not out of a summary.
const countIn = (rel, re) => (read(rel).match(re) || []).length;
const storePass = countIn(ev + '/h07g7b-store-focus.txt', /^--- PASS/gm);
const storeFail = countIn(ev + '/h07g7b-store-focus.txt', /^--- FAIL/gm);
const storeSkip = countIn(ev + '/h07g7b-store-focus.txt', /^--- SKIP/gm);
check(storePass === 4 && storeFail === 0 && storeSkip === 0, 'the four tombstone cases re-counted from their own log', `pass=${storePass} fail=${storeFail} skip=${storeSkip}`);
const beOk = countIn(ev + '/h07g7b-backend.txt', /^ok\s/gm);
const beFail = countIn(ev + '/h07g7b-backend.txt', /^FAIL/gm);
check(beOk === 13 && beFail === 0, 'backend full regression re-counted from its own log', `ok_packages=${beOk} FAIL=${beFail}`);
const web = read(ev + '/h07g7b-web3-suite.txt');
check(Number((web.match(/^ℹ pass (\d+)/m) || [])[1]) === 130 && Number((web.match(/^ℹ fail (\d+)/m) || [])[1]) === 0, 'web3 contract suite re-counted from its own log', 'pass=130 fail=0');
check(countIn(ev + '/h07g7b-migration-continuity.txt', /const=44/gm) === 1 && countIn(ev + '/h07g7b-migration-continuity.txt', /this_round_added_migrations=1/gm) === 1,
  'migration continuity snapshot still says 44 and one added', 'const=44 this_round_added_migrations=1');

// ------------------------------------------------------- documentation-truth gate: re-run, do not inherit
let gateOut = '';
let gateExit = 0;
try {
  gateOut = execFileSync(process.execPath, [E(ev + '/h07g7b-doc-anchors.mjs')], { cwd: root, encoding: 'utf8' });
} catch (e) {
  gateOut = String(e.stdout || '') + String(e.stderr || '');
  gateExit = typeof e.status === 'number' ? e.status : 1;
}
const gt = gateOut.match(/total=(\d+) pass=(\d+) fail=(\d+)/) || [];
check(gateExit === 0 && gt[1] === '49' && gt[2] === '49' && gt[3] === '0', 'documentation-truth gate re-run here passes with all 49 anchors', `exit=${gateExit} total=${gt[1]} pass=${gt[2]} fail=${gt[3]}`);
fs.writeFileSync(E(ev + '/h07g7b-doc-anchors-inside-close.txt'), gateOut.replace(/\r/g, '') + `exit=${gateExit}\n`);

// Three absence claims, measured directly rather than through that gate.
const httpapiGo = walk('apps/server/internal/httpapi').filter((f) => f.endsWith('.go'));
const httpWithLiteral = httpapiGo.filter((f) => read(f).includes('project-files'));
check(!fs.existsSync(E('apps/server/internal/httpapi/routes_project_files.go')) && !fs.existsSync(E('apps/web3/src/api/projectFiles.ts')),
  'the two files this segment says do not exist still do not', 'routes_project_files.go and src/api/projectFiles.ts absent');
check(httpWithLiteral.length === 0, 'no httpapi Go file mentions project-files', `httpapi_go_files=${httpapiGo.length} with_literal=${httpWithLiteral.length}`);

// Who calls the new tombstone port in production Go: the file that defines it, and nobody else.
const prodGo = ['apps/server', 'modules/resourcefs'].flatMap(walk).filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'));
const goneDefiners = prodGo.filter((f) => read(f).includes('ProjectFileGoneByEntryID'));
const goneCallers = goneDefiners.filter((f) => !f.endsWith('project_file_identity.go'));
check(goneDefiners.length === 1 && goneCallers.length === 0,
  'the tombstone port has exactly its own definition and zero production callers', `files=${goneDefiners.join(',') || 'none'} callers=${goneCallers.length}`);

// Applied migrations 0035-0043: byte-identical to every EARLIER record that holds them, and all older than 0044.
// Three earlier sources, none of them this round's own record — comparing a file only against the record that
// was written from it a minute ago would prove nothing about whether the file changed.
const migDir = 'apps/server/internal/store/migrations';
const migFiles = fs.readdirSync(E(migDir)).filter((f) => /^00(?:3[5-9]|4[0-3])_.*\.sql$/.test(f)).sort();
const asMap = (obj, upperKeys) => Object.fromEntries(Object.entries(obj).map(([k, v]) => [(upperKeys ? k.replace(/\\/g, '/') : k), v.toUpperCase()]));
const earlierRecords = [
  { name: 'h07f close', map: asMap(jread(ev + '/h07f-storage-post-checkpoint-verification.json').applied_migrations.hashes, false) },
  { name: 'h07f fingerprint', map: asMap(jread(ev + '/h07f-storage-backend-verification.json').source_hashes, true) },
  { name: 'h07g7a fingerprint', map: asMap(prior.source_hashes, true) },
];
let driftMig = 0;
const migHashes = {};
const migHeldBy = {};
for (const f of migFiles) {
  const rel = migDir + '/' + f;
  const h = upper(fs.readFileSync(E(rel)));
  migHashes[f] = h;
  const holders = earlierRecords.filter((r) => r.map[f] !== undefined || r.map[rel] !== undefined);
  const mismatched = holders.filter((r) => (r.map[f] !== undefined ? r.map[f] : r.map[rel]) !== h);
  migHeldBy[f] = { records: holders.map((r) => r.name), mismatched: mismatched.map((r) => r.name) };
  if (holders.length === 0 || mismatched.length > 0) driftMig++;
}
const mtimeMs = (f) => fs.statSync(E(path.join(migDir, f))).mtimeMs;
const newestApplied = Math.max(...migFiles.map(mtimeMs));
const when44 = mtimeMs('0044_project_file_delete_entry_identity.sql');
check(migFiles.length === 9 && driftMig === 0, 'the nine applied migrations match every earlier record that holds them and none is unheld', `files=${migFiles.length} drifted=${driftMig} min_records_holding_one=${Math.min(...Object.values(migHeldBy).map((h) => h.records.length))}`);
check(newestApplied < when44, 'every applied migration predates 0044 (epoch comparison, not ISO string)', `newest_applied_utc=${new Date(newestApplied).toISOString()} mtime_0044_utc=${new Date(when44).toISOString()}`);

// The four code mtimes this segment claims, measured now.
const measured = {};
for (const f of Object.keys(CODE_MTIMES)) measured[f] = hk(fs.statSync(E(f)).mtimeMs);
const lateCode = Object.keys(CODE_MTIMES).filter((f) => measured[f] !== CODE_MTIMES[f]);
check(lateCode.length === 0, 'each claimed code landing minute is the file mtimes real value', `mismatched=${lateCode.join(',') || 'none'}`);
const firstGreen = Math.min(...gates.filter((r) => r.captured).map((r) => hkMs(r.captured)));
const afterGates = DECLARED_POSIX.filter((f) => fs.statSync(E(f)).mtimeMs > firstGreen);
const redTime = hkMs(jread(ev + '/h07g7b-gates-summary.json').rows.find((r) => r.kind === 'preserved').captured);
check(afterGates.length === 0 && redTime < Math.min(...DECLARED_POSIX.map((f) => fs.statSync(E(f)).mtimeMs)),
  'the test-first red predates every declared code file, and no code file was touched after the first green gate', `first_green_capture=${hk(firstGreen)} late=${afterGates.length}`);

// The shared development database is still only stat-ed, and still the same bytes it was.
const priorClose = jread(ev + '/h07g7a-post-checkpoint-verification.json');
const sharedDb = path.join(process.env.TEMP || '', 'mpack-data', 'mpackstation.db');
let shared;
try {
  const st = fs.statSync(sharedDb);
  shared = { path: sharedDb, size: st.size, mtime: st.mtime.toISOString(), opened: false, migrated: false, written: false };
} catch (e) {
  shared = { path: sharedDb, error: String(e.code || e) };
}
const ps = priorClose.shared_database;
check(shared.size === ps.size && shared.mtime === ps.mtime, 'shared development database unchanged (stat only, never opened)', `size=${shared.size} mtime=${shared.mtime} recorded_before=${ps.size}/${ps.mtime}`);

// The document chain: the stamp is a clock reading taken one second before the four relay documents were
// written. The API contract is not one of them — it was written first, to document code that had landed
// nine minutes earlier, so it is measured against that code and not against the reading. Demanding all five
// be newer than 08:57:56 asserted a minute the contract never claimed to obey.
const DOCS = ['docs/active/api/project-files.md', 'docs/active/architecture/resourcefs-agent-playbook.md', 'docs/active/issues/backend-project-filesystem-progress.md', 'docs/active/project-state/HANDOFF.md', 'docs/active/project-state/history/2026-10-11-h07-delete-entry-tombstone-session-summary.md'];
const docMtimes = {};
for (const f of DOCS) docMtimes[f] = hk(fs.statSync(E(f)).mtimeMs);
const stamp = '2026-10-11 08:57:56';
const CONTRACT = 'docs/active/api/project-files.md';
const RELAY = DOCS.filter((f) => f !== CONTRACT);
const lastCodeMs = Math.max(...Object.values(CODE_MTIMES).map(hkMs));
const beforeStamp = RELAY.filter((f) => hkMs(docMtimes[f]) < hkMs(stamp));
check(beforeStamp.length === 0, 'the four relay documents this segment wrote are all newer than its declared clock reading', `stamp=${stamp} oldest_relay_mtime=${RELAY.map((f) => docMtimes[f]).sort()[0]}`);
check(hkMs(docMtimes[CONTRACT]) > lastCodeMs && hkMs(docMtimes[CONTRACT]) < hkMs(stamp),
  'the API contract landed between the code it documents and the relay stamp', `contract_mtime=${docMtimes[CONTRACT]} last_code_mtime=${hk(lastCodeMs)} stamp=${stamp}`);
const prog = read('docs/active/issues/backend-project-filesystem-progress.md');
const play = read('docs/active/architecture/resourcefs-agent-playbook.md');
const hand = read('docs/active/project-state/HANDOFF.md');
const rep = read('docs/active/project-state/history/2026-10-11-h07-delete-entry-tombstone-session-summary.md');
check(prog.includes(stamp) && play.includes('第七段·下之一') && hand.includes('当前实施会话 · 2026-10-11 08:58:30') && rep.includes('cp-2026-10-11-h07-delete-entry-tombstone'),
  'the documentation chain names this segment in all four places', `progress=${prog.includes(stamp)} playbook=${play.includes('第七段·下之一')} handoff=${hand.includes('当前实施会话 · 2026-10-11 08:58:30')} report=${rep.includes('cp-2026-10-11-h07-delete-entry-tombstone')}`);
// The arithmetic has to be right where THIS segment speaks. HANDOFF and the playbook both still carry
// last round's paragraph, and that paragraph's own 25 行＝22 行 was true for its round, so a whole-file
// includes() could be satisfied by a sentence that says nothing about this one. Each document is measured
// inside its this-round window; separately, no live document may still claim the superseded 24/21.
const ARITH = ['25行＝22行', '25 行＝22 行'];
const SUPERSEDED = ['24行＝21行', '24 行＝21 行'];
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
const arith = [['progress', prog], ['playbook', play], ['handoff', hand], ['report', rep]].map(([name, text]) => {
  const w = thisRoundWindow(name, text);
  return { name, lines: w.split(/\r?\n/).length, present: ARITH.some((a) => w.includes(a)), stale: SUPERSEDED.filter((s) => text.includes(s)) };
});
const arithMissing = arith.filter((r) => !r.present).map((r) => `${r.name}(window_lines=${r.lines})`);
const arithStale = arith.filter((r) => r.stale.length > 0).map((r) => r.name + ':' + r.stale.join('/'));
check(arithMissing.length === 0 && arithStale.length === 0,
  'each of the four documents states the ledger arithmetic inside its own this-round paragraph, and none still says 24/21',
  `missing=${arithMissing.join(',') || 'none'} stale=${arithStale.join(',') || 'none'}`);

function unresolvedLinks(rel) {
  const text = read(rel);
  const dir = path.posix.dirname(rel);
  const out = [];
  for (const m of text.matchAll(/\]\((?!https?:)([^)\s#]+)(?:#[^)\s]*)?\)/g)) {
    const target = path.posix.normalize(path.posix.join(dir, m[1]));
    if (!fs.existsSync(E(target))) out.push(m[1]);
  }
  return out;
}
const newDocLinks = unresolvedLinks('docs/active/project-state/history/2026-10-11-h07-delete-entry-tombstone-session-summary.md');
check(newDocLinks.length === 0, 'every relative link this segment wrote resolves', `report_unresolved=${newDocLinks.join(',') || 'none'}`);

// -------------------------------------------------------------------------- worktree discipline
function porcelain() {
  return execFileSync('git', ['status', '--porcelain', '-uall'], { cwd: root, encoding: 'utf8', maxBuffer: 1 << 28 })
    .split(/\r?\n/).filter((l) => l.length > 0);
}
const head = execFileSync('git', ['rev-parse', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
const branch = execFileSync('git', ['rev-parse', '--abbrev-ref', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
const staged = execFileSync('git', ['diff', '--cached', '--name-only'], { cwd: root, encoding: 'utf8' }).split(/\r?\n/).filter(Boolean);
const lines = porcelain();
const newFp = fpFrom(lines);
check(staged.length === 0 && head === 'e683b07db64bce838964451e31f8267a0db4f3db' && branch === 'DEV_2610-WK2', 'worktree discipline holds', `staged=${staged.length} head=${head.slice(0, 7)} branch=${branch}`);

// --------------------------------------------------------------------------- state.json, one write
const stateRel = 'docs/active/project-state/state.json';
const stateText = fs.readFileSync(E(stateRel), 'utf8');
check(JSON.stringify(JSON.parse(stateText), null, 2).replace(/\n/g, '\r\n') + '\r\n' === stateText, 'state.json round-trips byte exactly under its declared format', `chars=${stateText.length}`);
const state = JSON.parse(stateText);
check(state.repository.working_tree_fingerprint === fpFrom(state.repository.status_porcelain),
  'the previously registered worktree fingerprint is reproducible from the registered porcelain list', `registered=${state.repository.working_tree_fingerprint.slice(0, 18)} porcelain_lines=${state.repository.status_porcelain.length}`);

// porcelain v1 puts a two-character status column in front of every path, and `\w+` does not match the `??`
// of an untracked entry. Extracting with that regex left this segment's own new files carrying their status
// column while the ownership lists they are compared against are plain paths, so its migration, its test
// and its report were reported as somebody else's work. Slice the fixed-width column, on both sides.
const pathOf = (l) => { const body = l.slice(3); const arrow = body.lastIndexOf(' -> '); return arrow === -1 ? body : body.slice(arrow + 4); };
const registered = new Set(state.repository.status_porcelain.map(pathOf));
const nowPaths = lines.map(pathOf);
const added = nowPaths.filter((p) => !registered.has(p));
const gone = [...registered].filter((p) => !new Set(nowPaths).has(p));
// The previous segment wrote its own closing record after it had registered the tree, so that single path is
// an addition that is not this segment's work. It is named here instead of being absorbed by a prefix rule.
const PRIOR_ROUND_WRITE = ev + '/h07g7a-post-checkpoint-verification.json';
const ownRound = (p) => p.includes('h07g7b') || DECLARED_POSIX.includes(p) || DOCS.includes(p);
const foreign = added.filter((p) => !ownRound(p) && p !== PRIOR_ROUND_WRITE);
const priorWrites = added.filter((p) => p === PRIOR_ROUND_WRITE);
check(foreign.length === 0 && gone.length === 0 && priorWrites.length === 1,
  'every path added since the registered snapshot belongs to this segment or is the prior segments own closing record, and none disappeared',
  `porcelain=${lines.length} registered=${registered.size} added=${added.length} own_segment=${added.length - foreign.length - priorWrites.length} prior_segment_close=${priorWrites.length} foreign=${foreign.length} gone=${gone.length}${foreign.length ? ' :: ' + foreign.slice(0, 5).join(',') : ''}`);
// The closing claim quotes these three figures, so they are asserted rather than merely written down.
check(added.length === 40 && added.length - foreign.length - priorWrites.length === 39 && priorWrites.length === 1,
  'the worktree delta has the exact shape the closing claim states', `added=${added.length} own_segment=${added.length - foreign.length - priorWrites.length} prior_segment_close=${priorWrites.length}`);

const structOld = '当前代码 schema 43（0043为上一段新增，实测0001—0043连续无缺号；H07第七段·上未新增任何migration）';
const structNew = '当前代码 schema 44（0044为本段新增，实测0001—0044连续无缺号；H07第七段·下之一把CurrentSchemaVersion由43推到44）';
const dbOld = '0040至0043都未在那里应用';
const dbNew = '0040至0044都未在那里应用';
check(state.repository.structure.includes(structOld) && state.repository.structure.includes(dbOld),
  'the two structure sentences this write is about to correct are still the registered ones', `struct=${state.repository.structure.includes(structOld)} db=${state.repository.structure.includes(dbOld)}`);

const task = state.tasks.find((t) => t.id === 'task-9e6b402b');
const evidenceBefore = task.evidence.length;
const relBefore = task.related_files.length;
check(task.verification === 'partial', 'the carrier task stays partial, this write promotes no acceptance status', `verification=${JSON.stringify(task.verification)} evidence_before=${evidenceBefore}`);

const claimBackend = 'H07第七段·下之一（契约「已知缺口」第8条定夺＋迁移0044）的后端门禁：逐道分开执行、台账由`h07g7b-gates-summary.mjs`从盘上重读汇编，所以每行`detail`是解析出来的而不是手抄的。25行＝22行带日志的命令（16道pass/fail门禁全部exit=0、2行快照、4行保留的失败原件）＋3行按已落盘记录求值的断言；22份日志的落盘时刻由台账逐行登记，起点实测08:40:59（test-first那道红的归档时刻），最后落盘的是文档门禁自己那份绿日志，本段不把窗口并成一个数。定向：四条tombstone身份用例逐个--- PASS／0FAIL／0SKIP（完成删除记上退役ID、未登记行不凭空获得身份且查找报未命中、写一次不可改而重复确认同一值放行、逐字节相同的重建复活），`internal/store`全量44.046s ok。全量：`go build ./...`与`go vet ./...`无输出、无缓存`go test -count=1 -p 1 ./...`13个包ok且FAIL 0（store 39.114s、service 68.070s、httpapi 20.579s）、独立模块`GOWORK=off`测试2个包ok且vet无输出、vendored匹配器4个包ok／1个无测试文件且vet无输出、两个Go模块`go mod verify`皆all modules verified、4个改动Go文件`gofmt -l`无输出、迁移连续性（44个文件、0001—0044无缺号、`store.go:41`常量44、本轮新增1条migration）。新写的文档门禁`h07g7b-doc-anchors.mjs`49条锚点全部命中（49/49/0），钉住0044的`:7/:12/:15-17`原文、0043的`:48/:53-54`、0041的`:7`「doubles as the tombstone record」与`:45-47`、delete的`:147/:161`、identity的`:304/:314`、tombstone查询形状（`status=\'complete\'`＋`ORDER BY created_at DESC,id DESC LIMIT 1`），并断言`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`不在树上、httpapi的`.go`里`project-files`字面量命中0个文件、`ProjectFileGoneByEntryID`在生产Go里只有定义处、目录表INSERT 1处、条目行写入点2处、`indexed`生产写入点0处、本领域`AddOutbox`写入点4处。四处保留的失败里三份是门禁脚本自己的毛病，四处过宽全部改的是检查本身：把裸串`project_file_gone`当违规来数（改成禁止被引号包住的Go字面量，要求不变）、把「不许把43说成当前值」按整文档扫（改成按文档点名引用＋只对生活接力段开窗，那一遍日志被后一遍覆盖、按疏失登记）、接力段窗口从文件头数30行（改成在两份「## 当前实施会话」标题之间取）、以及窗口收紧后禁止本段引用那句被推翻的话（改成按出现处判定，每处提及必须在同一处被推翻标记覆盖，裸断言照旧打红）。源码指纹后端2391个文件：相对上一段`h07g7a`（2389）新增2＋改动3＝恰好本轮声明的5个文件，`not_declared_by_this_round`与`declared_not_in_delta`皆空；相对长程基线`h02d-icon-bytes`（2367）新增24＋改动9、其余2358逐字节未变；解释不了的28条（改动8＋新增20）逐条归属到**具名**的更早一轮，且只有当那一轮自己的记录确实持有该路径的哈希才算归属，候选集是两份证据目录里除本轮之外的全部后端指纹记录，归属不了0条。`-race`本机不可用（cgo需gcc），本段不声称竞态证据。';
const claimFrontend = 'H07第七段·下之一的前端证据：本段一行未改`apps/web3`，三道前端门禁只证明「store多了一条migration与一个tombstone读端口之后，未改动的apps/web3仍全部通过、夹具仍逐字段比对live响应、生产构建仍成功」——契约测试130/130（`node --test tests/*.test.mjs`；`npm test`在这个包里是`tsc --noEmit`而不是测试套件）、`tsc --noEmit`通过、生产构建成功（7.35s、3687模块，唯一警告是既有的chunk体积提示）。源码指纹前端233个文件相对上一段`h07g7a`与长程基线`h02d-icon-bytes`的改动／新增／移除全为0。契约前置第7条（`src/api/projectFiles.ts`的zod schema、夹具与一条`*-contract.test.mjs`）仍未动，本段不声称任何前端行为变化。';
const claimArtifact = 'H07第七段·下之一的代码产出：新增`apps/server/internal/store/migrations/0044_project_file_delete_entry_identity.sql`（可空`entry_id`带named CHECK长度1—128（`:7`）、故意不唯一的tombstone查找索引`(pack_id,root_id,entry_id,created_at,id)`（`:12`）、写一次不可改的触发器只放行NULL→值（`:15-17`））与`project_file_delete_identity_test.go`（4条用例）；改`store.go`（`CurrentSchemaVersion` 43→44，`:41`）、`project_file_delete.go`（`:161`在删条目行`:147`之后同一事务里以`entry_id=COALESCE(entry_id,?)`把`:128`读到的ID写上，`nilIfEmpty`保证登记于铸造落地之前的行不凭空获得身份）与`project_file_identity.go`（读端口`ProjectFileGoneByEntryID`(`:314`)＋记录类型(`:304`)，只认`status=\'complete\'`）。410由此在存储侧可达、对外仍不可达：端口零调用者，八个端点、service方法与前端调用者一条都没多。索引不唯一是本轮测出的规则后果——`projectFileEntryID`掺路径与首次登记那一刻的revision，同位置用逐字节相同内容重建合法地二次出现同一ID，因此410的判据必须有序（先查活条目、查不到才查tombstone），已写回契约。保留策略沿用0041自己写明的两条（`:45-47`未决意图不许擦掉、已完成tombstone随根级联退出），未新增清理任务。';
const claimClose = 'H07第七段·下之一的收尾核验（本条就是它写的记录）：`state.json`按原格式回写——CRLF、两空格缩进、逐字节往返一致，回写前断言旧工作树指纹确实等于`sha256:`＋对旧`status_porcelain`按`\n`连接求出的哈希。逐项重测而不是继承台账结论：两份源码指纹记录里的2391＋233个路径逐个重新打开求哈希（缺失0、哈希不一致0）且按记录自己声明的选取规则当场重算文件数相等；相对上一段的delta仍是新增2＋改动3、解释不了0条，相对长程基线的28条遗留（改动8＋新增20）逐条归属到具名的更早一轮，认领的那一轮必须自己持有该路径的哈希，候选集为两份证据目录里除本轮之外的全部后端指纹记录；台账25行重新分类仍是16／2／4／3，每行的exit从日志里重新读出且与台账一致，盘上本轮`.txt`没有一个无人认领者；计数从日志本身重数（store `--- PASS`4／FAIL 0／SKIP 0，后端`ok`13个包／FAIL 0，模块2个包ok，web3 pass 130／fail 0，迁移连续性const=44与本轮新增1条）；文档门禁在这里重新执行一遍（exit=0、49/49/0，日志留在`h07g7b-doc-anchors-inside-close.txt`）而不是引用它的日志；`routes_project_files.go`与`src/api/projectFiles.ts`此刻仍不存在、httpapi的`.go`里`project-files`字面量命中0个文件、`ProjectFileGoneByEntryID`在生产Go里只有定义处（这三条是此刻重测）；九份已应用迁移（0035—0043）逐文件与**更早**的记录比对（`h07f`收尾记录自带的8条哈希、`h07f`与`h07g7a`两份源码指纹记录），每份都被至少一条更早记录持有、漂移0个——只同本轮自己刚写的那份记录比不算证据；mtime全部早于0044（按epoch比较）；本段声称的五个代码落盘分钟逐个等于文件真实mtime（08:41:38 store.go／08:41:55 0044与delete.go／08:42:12 identity.go／08:42:31 测试）——第一遍这里登记错了两个文件各自的分钟（把delete.go写成08:42:12、identity.go写成08:42:31，那第三个分钟其实是测试文件的），收尾按盘实测把它打红并拒绝写state.json，改的是这张表，test-first红的归档时刻早于五个声明文件，而没有任何代码文件晚于第一道绿门禁；共享开发库`%TEMP%\\mpack-data\\mpackstation.db`此刻size与mtime与上一段记录一致（仍然只`stat`、没有打开、没有迁移、没有写）；文档链按两种时刻分别衡量：四份接力文档（playbook／进度／HANDOFF／本轮报告）的mtime都晚于本段声明的时钟读数08:57:56（这正是「读数取在写文档之前一秒」的含义），而API契约`docs/active/api/project-files.md`写在更早的08:51:42，它不属于那份读数管得到的链，它按它描述的那批代码衡量——实测晚于本段最后一个代码落盘时刻08:42:31、早于该读数。（第一遍收尾把五份文档一起要求晚于08:57:56，于是一条契约从没承诺过的分钟把它打红；改的是这条要求本身的适用范围，不是放松它。），四份文档在本段自己那一段里写着台账自己产出的算术（HANDOFF与playbook都还留着上一段那句「25 行＝22 行」，那句对它自己那一轮是真的，所以「整篇文档含有这句」不算通过；同时任何一份都不许再出现已被推翻的24/21）；本段新写报告的相对链接全部可解析。工作树纪律：staged 0、HEAD`e683b07`与分支`DEV_2610-WK2`未变；porcelain `-uall`相对登记的清单新增40条、消失0条，其中39条属于本段（`h07g7b`前缀的证据文件、本轮新增的两个声明文件与本轮报告），另1条是上一段收尾自己写的那份记录——它在登记工作树之后才落盘，逐条点名而不靠前缀放过；这三个数（40／39／1）由一条专门的断言钉住，因为收尾的话把它们写进了句子。第一遍这里报的是「4条外人」，那又是取路径的办法错了：porcelain每行前面是两个字符的状态列，而`w+`匹配不到未跟踪条目的`??`，于是本段自己的新增文件带着`?? `去和一份干净路径的清单比，把自己的迁移、测试与报告说成了别人家的；改的是提取方式（按固定宽度切掉状态列，登记侧与当前侧同一个函数、含` -> `的重命名取右侧），不是「不许有外人」这条纪律。本脚本第一遍在长程基线归属那一条上打红并拒绝写state.json（`h07g7b-post-checkpoint-verification-refused.json`、exit=1）：红的是收尾脚本自己——它把归属依据手抄成`h07g7a`与`h07f`两轮记录的`this_round_files`，于是20条无人认领，而那28条本来就被指纹记录归给「a prior H07 round record」这样一句不点名的话。改法是同时收紧与放宽：候选集换成两份证据目录里除本轮之外的全部后端指纹记录，而认领的门槛提高了——某轮要认一条文件，它自己的`source_hashes`里就得真有那条路径。本记录对代码树只读：不构建、不测试、不开库、不staged，写出的只有state.json、本记录与门禁在这里重跑的那份日志。这一段没有把任何任务的验收状态改成通过，载体任务仍是`partial`。';

task.evidence.push(
  { type: 'validation', level: 'observed', claim: claimBackend, source: ev + '/h07g7b-gates-summary.json' },
  { type: 'validation', level: 'observed', claim: claimFrontend, source: ev + '/h07g7b-frontend-verification.json' },
  { type: 'artifact', level: 'observed', claim: claimArtifact, source: 'apps/server/internal/store/migrations/0044_project_file_delete_entry_identity.sql' },
  { type: 'validation', level: 'observed', claim: claimClose, source: ev + '/h07g7b-post-checkpoint-verification.json' },
);
const relNew = DECLARED_POSIX.concat(DOCS).concat([ev + '/h07g7b-gates-summary.json', ev + '/h07g7b-doc-anchors.mjs', ev + '/h07g7b-close.mjs']);
const addedRel = relNew.filter((f) => !task.related_files.includes(f));
task.related_files.push(...addedRel);
const nowIso = new Date().toISOString();
task.updated_at = nowIso;

state.checkpoint.id = 'cp-2026-10-11-h07-delete-entry-tombstone';
state.checkpoint.updated_at = nowIso;
state.checkpoint.note = 'H07第七段·下之一落地的是契约「已知缺口」第8条的定夺与它的存储那一半，不是一句「待定夺」的推迟：410`project_file_gone`保留（它已写进契约错误表并被前端契约引用，并进404是拿已发布的语义去迁就实现缺口），落法是给删除自己留下的那条记录补上身份而不是新建一张会与它漂移的表（`0041:7`本来就写着删除意图表「doubles as the tombstone record」）。新增`migrations/0044_project_file_delete_entry_identity.sql`：可空`entry_id`（`:7`，named CHECK长度1—128，形状照`0043:48`）、**故意不唯一**的tombstone查找索引`(pack_id,root_id,entry_id,created_at,id)`（`:12`）、写一次不可改的触发器（`:15-17`，与`0043:53-55`同一条「只放行NULL→值」例外）。索引不唯一不是妥协而是本轮测出的规则后果：`projectFileEntryID`掺的是路径与首次登记那一刻的内容版本，同一路径删掉再用逐字节相同的内容重建，两个输入都没变，同一个ID合法地第二次出现，两次合法删除必须各留一行——回归`TestIdenticalRecreationAfterDeleteReturnsTheSameID`钉住它并断言查找报最新那条。**因此410的判据必须是有序的**：先查活条目，查不到才查tombstone；顺序反了就把一个还活着的条目报成已消失。写入点在`FinishDelete`：条目行删掉（`project_file_delete.go:147`）之后、同一事务里把`:128`从`entryAt`读到的ID以`entry_id=COALESCE(entry_id,?)`写上（`:161`），`nilIfEmpty`保证登记于铸造落地之前的行不会在被删除那一刻凭空获得身份；读端口`Repository.ProjectFileGoneByEntryID`（`project_file_identity.go:314`，记录类型`:304`）只认`status=\'complete\'`、`ORDER BY created_at DESC,id DESC LIMIT 1`。`CurrentSchemaVersion`由43推到44（`store.go:41`），实测0001—0044连续无缺号（44个文件、本轮新增1条），`migration_test`的`MAX(version)`与`COUNT(*)`两处断言读的就是这个常量。保留策略沿用0041自己写明的两条：未决意图不许擦掉（`0041:45-47`）、已完成的tombstone随根目录级联退出（根都没了就没有ID空间可回答410），本段不新增任何清理任务。测试先行的红留在盘上：四条用例先败在`f.repo.ProjectFileGoneByEntryID undefined`（`h07g7b-store-red.txt`、exit=1），实现后4/4`--- PASS`／0FAIL／0SKIP、`internal/store`全量44.046s ok。门禁不是一份电池一次跑完而是逐道分开执行、台账由`h07g7b-gates-summary.mjs`从盘上重读汇编：25行＝22行带日志的命令（16道exit=0、2行快照、4行保留的失败原件）＋3行按已落盘记录求值的断言，起点实测08:40:59、最后落盘的是文档门禁自己那份绿日志。文档门禁红过三遍、四处断言过宽，改的都是脚本而不是断言：把裸串`project_file_gone`当违规来数（改成禁止被引号包住的Go字面量，「状态码还没有发射点」这个要求一个字没变）、把「不许把43说成当前值」按整文档扫数字（改成按文档点名引用＋只对生活接力段开窗，抓到它的那一遍日志被后一遍覆盖、没能留下，按疏失登记）、接力段窗口从文件头数30行因而继承了上一段当时为真的那句43（改成在两份「## 当前实施会话」标题之间取），以及窗口收紧后仍然禁止接力段引用那句被推翻的话（改成按出现处判定：每处提及必须在同一处文字里被推翻标记覆盖，裸一句「常量是43」照样打红；绿的那一遍带实测计数mentions=1／unrefuted=0，一个永远不会红的断言不值得写进门禁）。第一遍里其余五条红（四份活文档还没同步、本轮阶段报告当时还不存在）是门禁说对了话，改的是文档。本段代码落盘时刻按mtime实测登记（08:41:38 `store.go`／08:41:55 0044与`project_file_delete.go`／08:42:12 `project_file_identity.go`／08:42:31 它的测试），进度条目的08:57:56是写接力文档链之前一秒的时钟读数而不是写入时刻，收尾当场复测四份接力文档都晚于它；API契约更早写完（08:51:42），按它描述的那批代码衡量：晚于最后的代码落盘时刻08:42:31、早于那个读数。**对外仍然到不了410**：端口零调用者，八个端点、`routes_project_files.go`、service方法与`apps/web3`的调用者一条都没多，前置第5—7条仍是下一步唯一路径。`-race`本机不可用（cgo需gcc），本段不声称竞态证据。共享运行库仍是schema版本39且0040—0044都未在那里应用；本段未起停`scripts/dev.ps1`/`dev-stop.ps1`、未触碰`%TEMP%\\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），这一段由存储回归与文档门禁证明而不是由任何运行时行为证明；凡依赖跨平台语义的条款此刻只有Windows/NTFS实测背景。下一步顺序：service八个方法（410按有序判据：先活条目、再tombstone）→`routes_project_files.go`＋十六进制`parseIfMatch`→web3的zod与契约测试；登记扫描须先于真实包验收完成（07:14之前登记的行`entry_id`仍是`NULL`、`project_file_directories`仍是空表且登记端口零调用者）。H07第七段·下之一不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01、H02四段、H03与H07前六段各自验收仍pending，H04需用户当轮明示才开工。无提交或推送、未编辑任何已应用迁移（0035—0043逐文件哈希与mtime已复测漂移0）、未新增依赖、未reset/clean或广泛stage他人既有改动，`pack-44a01868d84cd1248352802b`与原导入备份保留。';

state.repository.working_tree_fingerprint = newFp;
state.repository.status_porcelain = lines;
state.repository.staged_paths = [];
state.repository.structure = state.repository.structure.replace(structOld, structNew).replace(dbOld, dbNew);
state.next_session.recommended_item = 'task-9e6b402b';
if (!state.next_session.read_first.includes(repPath())) {
  const i = state.next_session.read_first.findIndex((f) => f.endsWith('backend-project-filesystem-progress.md'));
  state.next_session.read_first.splice(i + 1, 0, 'docs/active/project-state/history/2026-10-11-h07-delete-entry-tombstone-session-summary.md', ev + '/h07g7b-gates-summary.json');
}
function repPath() { return 'docs/active/project-state/history/2026-10-11-h07-delete-entry-tombstone-session-summary.md'; }

const failure = results.find((r) => !r.pass);
if (failure) {
  console.log('REFUSING TO WRITE state.json — first failing assertion: ' + failure.name + ' :: ' + failure.detail);
  fs.writeFileSync(E(ev + '/h07g7b-post-checkpoint-verification-refused.json'), JSON.stringify({ timestamp: hk(), assertions: results }, null, 2) + '\n');
  process.exit(1);
}

const outText = JSON.stringify(state, null, 2).replace(/\n/g, '\r\n') + '\r\n';
fs.writeFileSync(E(stateRel), outText, 'utf8');
const backRaw = fs.readFileSync(E(stateRel), 'utf8');
const back = JSON.parse(backRaw);
const reTask = back.tasks.find((t) => t.id === 'task-9e6b402b');
check(backRaw === outText && JSON.stringify(JSON.parse(backRaw), null, 2).replace(/\n/g, '\r\n') + '\r\n' === backRaw, 'state.json re-read from disk round-trips byte exactly', `chars=${backRaw.length}`);
check(back.checkpoint.id === 'cp-2026-10-11-h07-delete-entry-tombstone' && reTask.evidence.length === evidenceBefore + 4 && reTask.related_files.length === relBefore + addedRel.length && back.repository.working_tree_fingerprint === newFp && back.repository.status_porcelain.length === lines.length && back.repository.staged_paths.length === 0 && !back.repository.structure.includes(structOld) && back.repository.structure.includes(structNew),
  'the new state carries this segment', `checkpoint=${back.checkpoint.id} evidence=${evidenceBefore}->${reTask.evidence.length} related=${relBefore}->${reTask.related_files.length} porcelain=${lines.length}`);
check(fpFrom(back.repository.status_porcelain) === back.repository.working_tree_fingerprint, 'the newly written fingerprint is reproducible from the newly registered porcelain list', 'same function, same data');

const failed = results.filter((r) => !r.pass);
const record = {
  round: 'h07g7b',
  scope: 'closing verification for H07 slice seven (contract half): gap 8 settled as 410 kept, migration 0044, tombstone read port',
  timestamp: hk(),
  timezone: 'Asia/Hong_Kong',
  read_only_against_code_tree: true,
  writes: [stateRel, ev + '/h07g7b-post-checkpoint-verification.json', ev + '/h07g7b-doc-anchors-inside-close.txt'],
  assertion_count: results.length,
  failed: failed.length,
  assertions: results,
  evidence_inventory_before_this_record: before,
  ledger: { total_rows: rows.length, gates: gates.length, snapshots: snaps.length, kept_failures: kept.length, assertions: asRows.length, capture_window: led.log_capture_window },
  fingerprints: {
    backend: { paths: be.count, missing: be.missing.length, hash_mismatches: be.differ.length, live_selection: be.live, delta_added: dAdded.length, delta_changed: dChanged.length, unexplained: unexplained.length, long_baseline_changed_leftovers: leftovers.length, long_baseline_added_leftovers: leftoversAdded.length, long_baseline_candidate_records: earlierRounds.length, long_baseline_unattributed: unattributed.length, long_baseline_attribution: attribution },
    frontend: { paths: fe.count, missing: fe.missing.length, hash_mismatches: fe.differ.length, live_selection: fe.live, delta_vs_previous_segment: feDelta },
  },
  doc_gate_rerun: { exit: gateExit, total: Number(gt[1]), pass: Number(gt[2]), fail: Number(gt[3]), log: 'h07g7b-doc-anchors-inside-close.txt' },
  focused_counts: {
    store_tombstone: { pass: storePass, fail: storeFail, skip: storeSkip },
    backend_packages_ok: beOk, backend_fail: beFail, web3_pass: 130, web3_fail: 0,
  },
  absences_measured_now: {
    routes_project_files_go: fs.existsSync(E('apps/server/internal/httpapi/routes_project_files.go')),
    web3_projectFiles_ts: fs.existsSync(E('apps/web3/src/api/projectFiles.ts')),
    httpapi_go_files: httpapiGo.length, httpapi_files_mentioning_project_files: httpWithLiteral.length,
    tombstone_port_production_files: goneDefiners, tombstone_port_callers_outside_definition: goneCallers.length,
  },
  applied_migrations: { files: migFiles.length, hash_drift: driftMig, held_by: migHeldBy, hashes: migHashes, newest_applied_mtime_utc: new Date(newestApplied).toISOString(), mtime_0044_utc: new Date(when44).toISOString() },
  code_landing_measured: measured, code_landing_claimed: CODE_MTIMES,
  first_green_gate_capture: hk(firstGreen), test_first_red_capture: hk(redTime),
  shared_database: shared,
  documentation_chain: { declared_progress_stamp: stamp, doc_mtimes: docMtimes, relay_documents: RELAY, contract_document: { path: CONTRACT, measured_mtime: docMtimes[CONTRACT], measured_after: hk(lastCodeMs), measured_before: stamp }, ledger_arithmetic: arith, arithmetic_missing: arithMissing, arithmetic_superseded_present: arithStale, report_unresolved_links: newDocLinks },
  worktree: { staged: staged.length, porcelain_lines: lines.length, head, branch, added_since_registered: added.length, own_segment: added.length - foreign.length - priorWrites.length, prior_segment_close: priorWrites, foreign_added: foreign, disappeared: gone, path_extractor: 'fixed-width two-character status column; a rename arrow resolves to its right-hand path' },
  state_written: { checkpoint: back.checkpoint.id, updated_at: back.checkpoint.updated_at, note_length: back.checkpoint.note.length, evidence: reTask.evidence.length, related_files: reTask.related_files.length, fingerprint: back.repository.working_tree_fingerprint.slice(0, 18) + '…', chars: backRaw.length },
};
fs.writeFileSync(E(ev + '/h07g7b-post-checkpoint-verification.json'), JSON.stringify(record, null, 2) + '\n');
console.log(`assertions=${results.length} failed=${failed.length} checkpoint=${back.checkpoint.id} evidence=${evidenceBefore}->${reTask.evidence.length} related=${relBefore}->${reTask.related_files.length} porcelain=${lines.length} added=${added.length} foreign=${foreign.length} gone=${gone.length}`);
process.exit(failed.length === 0 ? 0 : 1);

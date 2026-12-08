// H07 slice seven (store half): the closing verification. Read-only against the code tree — it builds
// nothing, tests nothing, opens no database and stages nothing. It re-measures every claim this segment
// made instead of inheriting the ledger's conclusions, then performs one format-preserving write of
// docs/active/project-state/state.json and writes exactly two files: the new state and its own record.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7a-close.mjs
//
// It is one-shot by design: the two wording corrections below demand that their anchor hit exactly once,
// so a second run refuses to write rather than rewriting an already-corrected sentence.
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
const check = (cond, name, detail) => (cond ? results.push({ pass: true, name, detail }) : results.push({ pass: false, name, detail }));
const sha256 = (buf) => crypto.createHash('sha256').update(buf).digest('hex');
const upper = (buf) => sha256(buf).toUpperCase();
const fpFrom = (lines) => 'sha256:' + sha256(Buffer.from(lines.join('\n'), 'utf8'));

// ---------------------------------------------------------------- evidence inventory, measured first
const inv = fs.readdirSync(E(ev)).filter((f) => f.startsWith('h07g7a-'));
const listOf = (ext) => inv.filter((f) => f.endsWith(ext)).sort();
const before = { txt: listOf('.txt').length, mjs: listOf('.mjs').length, json: listOf('.json').length };

// ------------------------------------------------------------------ source fingerprints: re-open, re-hash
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

// The record's own selection rule, applied now: backend keys are repository-root-relative with
// backslashes, frontend keys are relative to apps/web3. Same pruning, same uppercase hex.
function replayRecord(rel, base, dirs) {
  const rec = jread(rel);
  const keys = Object.keys(rec.source_hashes);
  const missing = [];
  const differ = [];
  for (const key of keys) {
    const rel2 = key.replace(/\\/g, '/');
    const abs = base ? path.join(E(base), rel2) : E(rel2);
    let buf;
    try {
      buf = fs.readFileSync(abs);
    } catch {
      missing.push(key);
      continue;
    }
    if (upper(buf) !== rec.source_hashes[key]) differ.push(key);
  }
  let live = dirs.flatMap(walk);
  if (base) live = live.filter((f) => !f.endsWith('.tsbuildinfo'));
  const liveKeys = live.map((f) => (base ? path.posix.relative(base, f) : f).replace(/\//g, '\\'));
  return { rec, count: keys.length, missing, differ, live: liveKeys.length, rel };
}

const be = replayRecord(ev + '/h07g7a-backend-verification.json', null, ['modules/resourcefs', 'third_party/regexp2', 'apps/server']);
const fe = replayRecord(ev + '/h07g7a-frontend-verification.json', 'apps/web3', ['apps/web3']);
check(be.missing.length === 0 && be.differ.length === 0, 'backend fingerprint record re-verifies file by file', `paths=${be.count} missing=${be.missing.length} hash_mismatches=${be.differ.length}`);
check(fe.missing.length === 0 && fe.differ.length === 0, 'frontend fingerprint record re-verifies file by file', `paths=${fe.count} missing=${fe.missing.length} hash_mismatches=${fe.differ.length}`);
check(be.live === be.count, 'backend tree still selects the same number of files', `live=${be.live} recorded=${be.count}`);
check(fe.live === fe.count, 'frontend tree still selects the same number of files', `live=${fe.live} recorded=${fe.count}`);

// The delta against the segment-six record must still be exactly the four files this round declares.
const h07f = jread(ev + '/h07f-storage-backend-verification.json');
const declared = [
  'apps\\server\\internal\\store\\project_file_identity.go',
  'apps\\server\\internal\\store\\project_file_identity_test.go',
  'apps\\server\\internal\\store\\project_file_journal.go',
  'apps\\server\\internal\\store\\project_file_rename.go',
];
const dAdded = declared.filter((f) => !(f in h07f.source_hashes));
const dChanged = declared.filter((f) => f in h07f.source_hashes && h07f.source_hashes[f] !== be.rec.source_hashes[f]);
const unexplained = Object.keys(be.rec.source_hashes)
  .filter((k) => !declared.includes(k) && h07f.source_hashes[k] !== be.rec.source_hashes[k])
  .concat(Object.keys(h07f.source_hashes).filter((k) => !(k in be.rec.source_hashes)));
check(dAdded.length === 2 && dChanged.length === 2 && unexplained.length === 0, 'backend delta vs segment six is exactly the four declared files', `added=${dAdded.length} changed=${dChanged.length} unexplained=${unexplained.length}`);
const feH07f = jread(ev + '/h07f-storage-frontend-verification.json');
const feDelta = Object.keys(fe.rec.source_hashes).filter((k) => feH07f.source_hashes[k] !== fe.rec.source_hashes[k]).length;
check(feDelta === 0 && fe.rec.source_count === feH07f.source_count, 'frontend untouched against the segment-six record', `differing=${feDelta} count=${fe.rec.source_count}`);

// ------------------------------------------------------------------------ ledger: re-classify from disk
const led = jread(ev + '/h07g7a-gates-summary.json');
const rows = led.rows;
const cmdRows = rows.filter((r) => r.kind === 'command');
const asRows = rows.filter((r) => r.kind !== 'command');
const exitZero = cmdRows.filter((r) => r.exit === 0);
const snapshots = cmdRows.filter((r) => r.exit === null);
const preserved = cmdRows.filter((r) => typeof r.exit === 'number' && r.exit !== 0);
check(rows.length === 25 && cmdRows.length === 22 && asRows.length === 3, 'ledger still classifies 25 rows as 22 command plus 3 assertion', `rows=${rows.length} command=${cmdRows.length} assertion=${asRows.length}`);
check(exitZero.length === 16 && snapshots.length === 2 && preserved.length === 4, 'the 22 command rows split into 16 green gates, 2 snapshots and 4 preserved script failures', `exit0=${exitZero.length} snapshot=${snapshots.length} preserved_exit=${preserved.map((r) => r.exit).join('/')}`);
const missingLogs = cmdRows.filter((r) => r.log && !fs.existsSync(E(ev + '/' + r.log)));
check(missingLogs.length === 0, 'every command row names a log that is on disk', `missing_logs=${missingLogs.length}`);
const claimed = new Set(cmdRows.map((r) => r.log).filter(Boolean).concat(['h07g7a-gates-summary.txt', 'h07g7a-fingerprint-console.txt', 'h07g7a-close-console.txt']));
const unclaimed = listOf('.txt').filter((f) => !claimed.has(f));
check(unclaimed.length === 0, 'no text log on disk is unclaimed by the ledger', `unclaimed=${unclaimed.join(',') || 'none'}`);

// Counts must come out of the logs themselves, not out of a summary.
const countIn = (rel, re) => (read(rel).match(re) || []).length;
const storePass = countIn(ev + '/h07g7a-store-focus.txt', /^--- PASS/gm);
const storeFail = countIn(ev + '/h07g7a-store-focus.txt', /^--- FAIL/gm);
const storeSkip = countIn(ev + '/h07g7a-store-focus.txt', /^--- SKIP/gm);
check(storePass === 12 && storeFail === 0 && storeSkip === 0, 'store identity cases re-counted from their own log', `pass=${storePass} fail=${storeFail} skip=${storeSkip}`);
const beOk = countIn(ev + '/h07g7a-backend.txt', /^ok\s/gm);
const beFail = countIn(ev + '/h07g7a-backend.txt', /^FAIL/gm);
check(beOk === 13 && beFail === 0, 'backend full regression re-counted from its own log', `ok_packages=${beOk} FAIL=${beFail}`);
const web = read(ev + '/h07g7a-web3-suite.txt');
const wPass = Number((web.match(/^ℹ pass (\d+)/m) || [])[1]);
const wFail = Number((web.match(/^ℹ fail (\d+)/m) || [])[1]);
check(wPass === 130 && wFail === 0, 'web3 contract suite re-counted from its own log', `pass=${wPass} fail=${wFail}`);
check(countIn(ev + '/h07g7a-module-tests.txt', /^ok\s/gm) === 2, 'resourcefs module tests still report two green packages', 'ok=2');

// ------------------------------------------------- documentation-truth gate: re-run it, do not inherit it
let gateOut = '';
let gateExit = 0;
try {
  gateOut = execFileSync(process.execPath, [E(ev + '/h07g7a-doc-anchors.mjs')], { cwd: root, encoding: 'utf8' });
} catch (e) {
  gateOut = String(e.stdout || '') + String(e.stderr || '');
  gateExit = typeof e.status === 'number' ? e.status : 1;
}
const gt = gateOut.match(/total=(\d+) pass=(\d+) fail=(\d+)/) || [];
check(gateExit === 0 && gt[1] === '43' && gt[2] === '43' && gt[3] === '0', 'documentation-truth gate re-run here passes with all 43 anchors', `exit=${gateExit} total=${gt[1]} pass=${gt[2]} fail=${gt[3]}`);

// Three absence claims, measured directly rather than through that gate.
const httpapiGo = walk('apps/server/internal/httpapi').filter((f) => f.endsWith('.go'));
const httpWithLiteral = httpapiGo.filter((f) => read(f).includes('project-files'));
check(!fs.existsSync(E('apps/server/internal/store/routes_project_files.go')) && !fs.existsSync(E('apps/web3/src/api/projectFiles.ts')), 'the two files this segment says do not exist still do not', 'routes_project_files.go and src/api/projectFiles.ts absent');
check(httpWithLiteral.length === 0, 'no httpapi Go file mentions project-files', `httpapi_go_files=${httpapiGo.length} with_literal=${httpWithLiteral.length}`);

// Applied migrations 0035-0042 must be byte-identical to the previous record and all older than 0043.
const prior = jread(ev + '/h07f-storage-post-checkpoint-verification.json');
const priorHashes = prior.applied_migrations.hashes;
const migDir = 'apps/server/internal/store/migrations';
const migFiles = fs.readdirSync(E(migDir)).filter((f) => /^00(?:3[5-9]|4[0-2])_.*\.sql$/.test(f)).sort();
let drift = 0;
for (const f of migFiles) if (priorHashes[f] && upper(fs.readFileSync(E(path.join(migDir, f)))) !== priorHashes[f].toUpperCase()) drift++;
const mtimeMs = (f) => fs.statSync(E(path.join(migDir, f))).mtimeMs;
const newestApplied = Math.max(...migFiles.map(mtimeMs));
const when43 = mtimeMs('0043_project_file_directory_identity.sql');
check(migFiles.length === 8 && drift === 0, 'the eight applied migrations carry no hash drift against the segment-six record', `files=${migFiles.length} drifted=${drift}`);
check(newestApplied < when43, 'every applied migration predates 0043 (epoch comparison, not ISO string)', `newest_applied_utc=${new Date(newestApplied).toISOString()} mtime_0043_utc=${new Date(when43).toISOString()}`);

// This segment's four code files must not have been touched after the command gates began.
const firstCapture = Math.min(...cmdRows.filter((r) => r.captured).map((r) => hkMs(r.captured)));
const lateCode = declared.filter((f) => fs.statSync(E(f)).mtimeMs > firstCapture);
check(lateCode.length === 0, 'the four declared code files predate the first gate capture', `first_capture=${hk(firstCapture)} late=${lateCode.length}`);

// The shared development database is still only stat-ed, and still the same bytes it was.
const sharedDb = path.join(process.env.TEMP || '', 'mpack-data', 'mpackstation.db');
let shared;
try {
  const st = fs.statSync(sharedDb);
  shared = { path: sharedDb, size: st.size, mtime: st.mtime.toISOString(), opened: false, migrated: false, written: false };
} catch (e) {
  shared = { path: sharedDb, error: String(e.code || e) };
}
const ps = prior.shared_database;
check(shared.size === ps.size && shared.mtime === ps.mtime, 'shared development database unchanged (stat only, never opened)', `size=${shared.size} mtime=${shared.mtime} recorded_before=${ps.size}/${ps.mtime}`);

// Timestamp alignment across the artifacts this segment wrote. The refuted landing minute may still appear
// in writing, but only where the very same line also refutes it — banning the string outright would also
// forbid the sentences that record the correction, which is the third defect this gate was caught in.
const REFUTATION = ['既不是', '错宣称', '错的宣称', '不实', '更正', '被推翻', '作废'];
const tsFiles = ['docs/active/tests/evidence/resourcefs-2026-10-11/h07g7a-gates-summary.txt', 'docs/active/tests/evidence/resourcefs-2026-10-11/h07g7a-backend-verification.json', 'docs/active/api/project-files.md', 'docs/active/architecture/resourcefs-agent-playbook.md', 'docs/active/issues/backend-project-filesystem-progress.md', 'docs/active/project-state/HANDOFF.md', 'docs/active/project-state/history/2026-10-11-h07-entry-identity-ports-session-summary.md'];
const tsScan = tsFiles.map((f) => {
  const hits = read(f).split(/\r?\n/).filter((l) => l.includes('2026-10-11 07:21'));
  return { file: path.basename(f), occurrences: hits.length, refuted_in_same_line: hits.filter((l) => REFUTATION.some((m) => l.includes(m))).length };
});
const staleDocs = tsScan.filter((r) => r.occurrences !== r.refuted_in_same_line).map((r) => r.file);
const stamps = {
  ledger_progress_entry: led.progress_entry_stamp,
  code_landing: led.code_landing,
  backend_record_timestamp: be.rec.timestamp,
  frontend_record_timestamp: fe.rec.timestamp,
  gate_log_capture_window: led.log_capture_window,
  refuted_stamp_occurrences: tsScan,
};
check(staleDocs.length === 0 && tsScan.reduce((n, r) => n + r.occurrences, 0) > 0 && led.progress_entry_stamp === '2026-10-11 07:33:50', 'every surviving mention of the refuted landing minute is refuted on its own line', `unrefuted_files=${staleDocs.join(',') || 'none'} occurrences=${tsScan.reduce((n, r) => n + r.occurrences, 0)} progress_stamp=${led.progress_entry_stamp}`);

// The documentation chain must name this segment in all four places.
const hist = 'docs/active/project-state/history/2026-10-11-h07-entry-identity-ports-session-summary.md';
const prog = read('docs/active/issues/backend-project-filesystem-progress.md');
const play = read('docs/active/architecture/resourcefs-agent-playbook.md');
const hand = read('docs/active/project-state/HANDOFF.md');
check(prog.includes('2026-10-11 07:33:50') && play.includes('第七段') && hand.includes('当前实施会话 · 2026-10-11 07:33:50') && fs.existsSync(E(hist)) && read(hist).includes('2026-10-11 07:33:50'), 'the documentation chain names this segment', `progress=${prog.includes('2026-10-11 07:33:50')} playbook=${play.includes('第七段')} handoff=${hand.includes('当前实施会话 · 2026-10-11 07:33:50')} report=${fs.existsSync(E(hist))}`);

// Relative links added by this segment's report must resolve.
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
const newDocLinks = unresolvedLinks(hist);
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

// Two corrections this segment owes, each applied only if its anchor is found exactly once. The
// porcelain figures they quote are the ones measured just above, before this script writes anything.
function replaceOnce(rel, from, to, label) {
  const text = read(rel);
  const hits = text.split(from).length - 1;
  if (hits !== 1) {
    results.push({ pass: false, name: 'doc correction ' + label, detail: `anchor hit ${hits} times, expected exactly 1 — refusing to write` });
    return false;
  }
  fs.writeFileSync(E(rel), text.replace(from, to), 'utf8');
  results.push({ pass: true, name: 'doc correction ' + label, detail: 'anchor hit once, rewritten' });
  return true;
}

check(staged.length === 0 && head === 'e683b07db64bce838964451e31f8267a0db4f3db' && branch === 'DEV_2610-WK2', 'worktree discipline holds', `staged=${staged.length} head=${head.slice(0, 7)} branch=${branch}`);

// --------------------------------------------------------------------------- state.json, one write
const stateRel = 'docs/active/project-state/state.json';
const stateText = fs.readFileSync(E(stateRel), 'utf8');
check(JSON.stringify(JSON.parse(stateText), null, 2).replace(/\n/g, '\r\n') + '\r\n' === stateText, 'state.json round-trips byte exactly under its declared format', `chars=${stateText.length}`);

const state = JSON.parse(stateText);
check(state.repository.working_tree_fingerprint === fpFrom(state.repository.status_porcelain), 'the previously registered worktree fingerprint is reproducible from the registered porcelain list', `registered=${state.repository.working_tree_fingerprint.slice(0, 18)} porcelain_lines=${state.repository.status_porcelain.length}`);
const structOld = '当前代码 schema 43（本轮新增migration 0043，实测0001—0043连续无缺号）';
check(state.repository.structure.includes(structOld), 'the structure sentence this write is about to correct is still the registered one', `hits=${state.repository.structure.split(structOld).length - 1}`);

const oldSet = new Set(state.repository.status_porcelain);
const newSet = new Set(lines);
const added = lines.filter((l) => !oldSet.has(l));
const gone = state.repository.status_porcelain.filter((l) => !newSet.has(l));
const roundOwned = (l) => /h07g7a|project_file_identity|entry-identity-ports|HANDOFF\.md|backend-project-filesystem-progress\.md|project-files\.md|resourcefs-agent-playbook\.md/.test(l);
const unexplainedAdd = added.filter((l) => !roundOwned(l));
check(gone.length === 0, 'no path disappeared from the worktree against the previously registered list', `gone=${gone.length}`);
check(unexplainedAdd.length === 0, 'every porcelain line added since the last checkpoint belongs to this round', `added=${added.length} unexplained=${unexplainedAdd.length} list=${unexplainedAdd.join(',') || 'none'}`);

if (!results.some((r) => !r.pass)) {
  check(exitZero.length + snapshots.length + preserved.length + 3 === before.txt, 'the evidence inventory in the handoff adds up against the ledger', `gates=${exitZero.length}+snapshots=${snapshots.length}+preserved=${preserved.length}+ledger+recorder+own_console=3 total=${before.txt}`);
  replaceOnce('docs/active/project-state/HANDOFF.md',
    '19份`h07g7a-*.txt`（命令日志、两份快照、两份保留的门禁失败原件、台账与记录器各自的console）、`h07g7a-source-fingerprint.mjs`＋`h07g7a-doc-anchors.mjs`＋`h07g7a-gates-summary.mjs`＋`h07g7a-close.mjs`，与`h07g7a-post-checkpoint-verification.json`',
    `${before.txt}份\`h07g7a-*.txt\`（${exitZero.length} 道通过的命令门禁日志、${snapshots.length} 份快照、${preserved.length} 份保留下来的门禁失败原件、1 份台账、1 份源码指纹记录器自己的 console 输出、1 份本收尾脚本的 console 输出）、${before.mjs}份\`.mjs\`（源码指纹记录器、文档门禁、台账汇编、本收尾脚本，前三份都可从仓库重跑）、${before.json}份\`.json\`（两份源码指纹记录、台账汇总）与收尾验证 \`h07g7a-post-checkpoint-verification.json\` 本身`,
    'handoff evidence inventory');
  replaceOnce('docs/active/project-state/HANDOFF.md',
    '本段收尾之后最终行数以`h07g7a-post-checkpoint-verification.json`与`state.json`为准，收尾会逐条解释新增与消失',
    `收尾在写下任何新文件之前实测为**${lines.length}**行（相对登记的${state.repository.status_porcelain.length}行新增${added.length}条，逐条点名都在\`h07g7a-post-checkpoint-verification.json\`的\`worktree.added_list\`里并全部归属本段：两个新Go文件、本段阶段报告、契约/playbook/进度记录/HANDOFF的改动、以及带\`h07g7a\`前缀的证据文件），解释不了的0条、消失${gone.length}条；本次收尾的console日志在这个数字里（shell在node启动前就创建了它），而这份记录本身不在它自己登记的这个数字里，两处HANDOFF措辞纠正不新增任何路径`,
    'handoff porcelain figure');
}

const nowIso = new Date().toISOString();
const task = state.tasks.find((t) => t.id === 'task-9e6b402b');
const evidenceBefore = task.evidence.length;
const relBefore = task.related_files.length;
check(task.verification === 'partial', 'the carrier task stays partial, this write promotes no acceptance status', `verification=${JSON.stringify(task.verification)} evidence_before=${evidenceBefore}`);

const claimBackend = 'H07第七段·上的后端门禁（逐道分开执行、日志由`h07g7a-gates-summary.mjs`从盘上重读再汇编，因此台账每行的`detail`是解析出来的而不是手抄的）：25行＝22行命令（16道pass/fail门禁全部exit=0、2行快照、4行保留下来的脚本自身失败）＋3行按已落盘记录求值的断言。命令日志的采集时刻实测2026-10-11 07:35:34→08:26:09（Asia/Hong_Kong；07:46:06之前是第一批命令，08:11:40与08:12:01是文档门禁在收尾重测里的一红一绿，08:26:09是收尾脚本第一次崩溃的console归档时刻，每行按自己的落盘时刻登记），盘上没有更早起始时刻的产物，本段因此不宣称更早的窗口。定向：store身份12条逐个`--- PASS`／0FAIL／0SKIP；独立模块`GOWORK=off`测试2个包ok且vet无输出；vendored匹配器4个包ok／1个无测试文件且vet无输出。全量：`go build ./...`与`go vet ./...`无输出、无缓存`go test -count=1 -p 1 ./...`13个包ok且FAIL 0（store 38.212s、service 67.104s、httpapi 20.490s）、两个Go模块`go mod verify`皆all modules verified、4个改动文件`gofmt -l`无输出、迁移连续性（43个文件、0001—0043无缺号、`store.go:41`常量43、本轮新增0条migration）。`h07g7a-doc-anchors.mjs`把43条锚点原文断言全部命中（43/43/0，检查的文件从3份增到5份），含身份文件11处、journal 2处、rename 4处、delete 3处、parse、`pack_scoped_repo.go`与`0043:48-49`/`:54`、`0035:63`，并断言`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`不在树上、httpapi的`.go`里`project-files`字面量命中0个文件、六个新端口生产调用者0处、目录表INSERT 1处、条目行写入点2处、`indexed`生产写入点0处、身份测试文件12条用例。四处脚本自身的失败按原样留档（`h07g7a-gofmt-broken-first-attempt.txt` exit=2、文档门禁把裸串07:21整体禁止的`h07g7a-doc-anchors-red-timestamp-assertion.txt` exit=1、收尾重测才抓到的「只禁完整日期形态仍然过宽」`h07g7a-doc-anchors-red-overbroad-timestamp-ban.txt` exit=1、收尾脚本第一次运行把state.json里的字符串状态`task.verification`当数组push而抛异常的`h07g7a-close-first-attempt-crashed.txt` exit=1），修的都是脚本不是断言；文档门禁第一次红（把`AddOutbox`按整个store包数却要求4）的日志被后一遍覆盖、没能留下，按疏失登记；保留下来的那份绿`h07g7a-doc-anchors-green-before-the-close-rerun.txt`带的是复制时刻而不是运行时刻，台账那一行的`detail`写明了这一点。源码指纹后端2389个文件：相对上一段`h07f-storage`（2387）改动2＋新增2＋移除0＝恰好本轮声明的那4个文件，`not_declared_by_this_round`与`declared_not_in_delta`皆空；相对长程基线`h02d-icon-bytes`（2367）改动9＋新增22、其余2358逐字节未变，剩下27个文件逐一按各段自己声明的`this_round_files`回落进H07第一至六段（归属27/27命中、归属不了0条）。记录器在自审后重跑一遍，2389＋233个哈希与第一份记录差异0，这也是五道门禁为重补退出标记而于07:42—07:45重跑期间代码树逐字节不变的证据。`-race`本机不可用（cgo需gcc），本段不声称竞态证据。';
const claimFrontend = 'H07第七段·上的前端证据：本段一行未改`apps/web3`，三道前端门禁只证明「store多了五个端口与两个ID生成器之后，未改动的apps/web3仍全部通过、夹具仍逐字段比对live响应、生产构建仍成功」——契约测试130/130（`node --test tests/*.test.mjs`；注意`npm test`在这个包里是`tsc --noEmit`而不是测试套件）、`tsc --noEmit`通过、生产构建成功（第一次7.38s、带退出标记的重跑7.06s，留盘的是后一份）。源码指纹前端233个文件相对上一段`h07f-storage`与长程基线`h02d-icon-bytes`的改动／新增／移除全为0。契约前置第7条（`src/api/projectFiles.ts`的zod schema、夹具与一条`*-contract.test.mjs`）仍未动，本段不声称任何前端行为变化。';
const claimArtifact = 'H07第七段·上的代码产出：新增`apps/server/internal/store/project_file_identity.go`（335行：`projectFileEntryID`在`:56`掺入首次登记那一刻的revision、`NewProjectFileDirectoryID`在`:62`只掺root+path、五个端口`ProjectFileEntryByID`(`:87`)／`ProjectFileDirectoryByID`(`:116`)／`ProjectFileDirectoryByPath`(`:127`)／`RegisterProjectFileDirectory`(`:140`)／`ProjectFileIdentitiesByPaths`(`:237`，一页两条查询、上限`maxProjectFileIdentityPaths = 500`条路径)）与`project_file_identity_test.go`（12条用例）；改`project_file_journal.go`（`:236`那句upsert铸造，冲突分支`entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)`守住已铸身份）与`project_file_rename.go`（`:210`只搬运`:58`读到的原行ID，无ID仍写`NULL`）。没有新增migration，`CurrentSchemaVersion`仍是43；八个端点、service方法与前端调用者一条都没多，六个新端口在生产里零调用者，`project_file_directories`仍是空表。契约前置第1条的铸造这一半由此落地：此后经写入链路新建或保存的文件都有可用ID，登记扫描仍不存在——07:14之前登记的行`entry_id`仍是`NULL`，因此已导入包里的既有文件与既有目录照旧只能列出、不能按ID保存/移动/删除。契约「已知缺口」第8条（删除连带删掉带ID的条目行，410`project_file_gone`今天不可达）必须在写service之前定夺。';
const claimClose = 'H07第七段·上的收尾核验（本条就是它写的记录）：`state.json`先按原格式回写——CRLF、两空格缩进、逐字节往返一致，回写前断言旧的工作树指纹确实等于`sha256:`＋对旧`status_porcelain`按`\\n`连接求出的哈希（能复现才说明随后写入的新指纹是同一函数作用于同一数据，不是抄来的数）。逐项重测而不是继承台账结论：两份源码指纹记录里的2389＋233个路径逐个重新打开求哈希，缺失0、哈希不一致0，且按记录自己声明的选取规则当场重算得到的文件数与记录相等；台账25行重新分类仍是22命令行／3断言行，22行里16行exit=0、2行快照、4行保留下来的脚本失败，每条命令行点名的日志都在盘上、盘上的文本日志没有无人认领者；定向计数从日志本身重数（store `--- PASS`12／FAIL 0／SKIP 0，后端`ok`13个包／FAIL 0，模块2个包ok，web3 pass 130／fail 0）；文档门禁在这里重新执行一遍（exit=0、43条锚点全命中）而不是引用它的日志；`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`此刻仍不存在、httpapi的41份`.go`里`project-files`字面量命中0个文件（这三条是此刻重测，不是继承）；八份已应用迁移（0035—0042）相对上一段记录哈希漂移0个且mtime全部早于0043（按epoch比较，不按ISO字符串比较——上一段就是栽在后者上）；本轮声明的4个代码文件没有一个在第一道命令门禁落盘（07:35:34）之后被改；共享开发库`%TEMP%\\mpack-data\\mpackstation.db`此刻size与mtime与上一段记录一致（仍然只`stat`、没有打开、没有迁移、没有写）；七份产物扫描那个被推翻的落地分钟：它若还出现，所在那一行必定同时把它否定掉（未否定的行数为0，断言从「这个串不许出现」收紧而来，因为记录更正本身的句子必须能写出被推翻的串）；本段新写报告的相对链接全部可解析。工作树纪律：staged 0、HEAD`e683b07`与分支`DEV_2610-WK2`未变，porcelain `-uall`相对登记的3121行新增若干条且逐条都能归属本段、消失0条。本记录对代码树只读：不构建、不测试、不开库、不staged，写出的只有state.json、本文件，外加对`HANDOFF.md`两处措辞的一次性纠正（锚点必须恰好命中一次，否则拒绝写入）。本脚本的第一次运行在两处HANDOFF纠正落盘之后、写state.json之前抛异常退出：它把`task.verification`当成数组来push，而state.json里那一栏是字符串状态；崩的时候state.json逐字节未变、台账未变、两份指纹记录未变，只有那两句纠正落了盘。改法是删掉那次push（每段的验收结论本来就走`task.evidence`四条），把两句纠正按原锚点还原之后重跑，所以本记录是第二次运行的产物。这一段没有把任何任务的验收状态改成通过，载体任务仍是`partial`。';

task.evidence.push(
  { type: 'validation', level: 'observed', claim: claimBackend, source: ev + '/h07g7a-gates-summary.json' },
  { type: 'validation', level: 'observed', claim: claimFrontend, source: ev + '/h07g7a-frontend-verification.json' },
  { type: 'artifact', level: 'observed', claim: claimArtifact, source: 'apps/server/internal/store/project_file_identity.go' },
  { type: 'validation', level: 'observed', claim: claimClose, source: ev + '/h07g7a-post-checkpoint-verification.json' },
);
const relNew = ['apps/server/internal/store/project_file_identity.go', 'apps/server/internal/store/project_file_identity_test.go', 'apps/server/internal/store/project_file_journal.go', 'apps/server/internal/store/project_file_rename.go', ev + '/h07g7a-gates-summary.json', ev + '/h07g7a-gates-summary.mjs', ev + '/h07g7a-backend-verification.json', ev + '/h07g7a-frontend-verification.json', ev + '/h07g7a-source-fingerprint.mjs', ev + '/h07g7a-doc-anchors.mjs', ev + '/h07g7a-close.mjs', ev + '/h07g7a-post-checkpoint-verification.json', hist];
const addedRel = relNew.filter((f) => !task.related_files.includes(f));
task.related_files.push(...addedRel);
task.updated_at = nowIso;

state.checkpoint.id = 'cp-2026-10-11-h07-entry-identity-ports';
state.checkpoint.updated_at = nowIso;
state.checkpoint.note = 'H07第七段·上落地的是契约前置第1条剩下的铸造那一半，不新增migration（0043的形状本来就够，缺的是把ID真写进去的人）：新增`store/project_file_identity.go`（335行）与`project_file_identity_test.go`（12条），改`project_file_journal.go`与`project_file_rename.go`。铸造点在写入完成那句upsert里（`project_file_journal.go:236`），冲突分支写`entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)`——同一句保证改写只换内容版本不换身份、不违反`0043:54`那条「铸过就不许改写」的触发器（它的`WHEN OLD.entry_id IS NOT NULL`只放行「空值填一次」这一步），并让扫描没触及的`NULL`行在下次被写入时自愈。移动那句（`project_file_rename.go:210`）不铸造，只把`:58`读到的原行ID带到新路径，原行没有就仍写`NULL`（`nilIfEmpty`），因为一次移动顺手造身份等于让「未登记」这个事实悄悄变成「已登记」。ID规则就此定稿并写回契约：文件侧掺入首次登记那一刻的revision（`:56`，同位置删掉再用不同字节重建必须拿到新ID），目录侧只掺root+path（`:62`，导出为`NewProjectFileDirectoryID`），`POST`与将来的登记扫描共用一个函数而不留两套口径。端口五个：`ProjectFileEntryByID`(`:87`)、`ProjectFileDirectoryByID`(`:116`)、`ProjectFileDirectoryByPath`(`:127`，按折叠过的`path_key`命中并报回存储拼写)、`RegisterProjectFileDirectory`(`:140`，同键同载荷重放返回原行、同键异载荷冲突、一键指两行按歧义拒绝、路径被文件占位映射成`ErrProjectFileDirectoryConflict`)、`ProjectFileIdentitiesByPaths`(`:237`，一页两条查询、上限500条路径)；四个哨兵把`ErrNotFound`/`ErrConflict`分包成service将来能直接翻成404/409/410的形状。本段测出四条事实：`indexed`不能用手工插入的解析行证明（0036的`project_file_parse_input_guard`会连`parse_run_inputs`与`succeeded`的`parse_runs`一起查，手造假权威被拒，测试因此改用真实发布器）；移动只把`status=\'pending\'`的变更行改到新路径（`project_file_rename.go:200`），所以`operationId`的准确含义是「本路径最新那条变更行背后的意图」；`project_file_directories`在生产里唯一的INSERT就是登记端口内部那条(`:183`)而它零调用者、表仍是0行——登记端口不等于登记已发生；删除会把带ID的条目行一起删掉（`project_file_delete.go:147`）而0041的删除意图按`path`/`path_key`记账不认ID，于是契约承诺的410`project_file_gone`今天不可达——已登记为契约「已知缺口」第8条，必须在写service之前定夺（补一份按ID记账的删除备忘，或把410并进404），不许用「按路径查tombstone」硬凑因为service手里只有ID。顺带更正两处文档欠账：`outbox_events`在本领域的写入点是四处不是三处（漏了`project_file_parse.go:129`那条`project_file_parsed`；`store`包生产Go里`AddOutbox`共6行＝本领域4处＋`mod_repo.go:355`的pack_lock＋`pack_repo.go:444`的方法定义），以及`ProjectFileDirectoryByPath`自加的长度上限已去掉（0043对目录路径只要求`length(path)>0`，登记得了却查不回是一个假约束）。门禁不是一份电池一次跑完而是逐道分开执行、台账由`h07g7a-gates-summary.mjs`从盘上重读再汇编：25行＝22行命令（16道exit=0、2行快照、4行保留下来的脚本自身失败）＋3行按已落盘记录求值的断言；命令日志的采集时刻实测07:35:34→08:26:09（07:46:06之前是第一批命令，08:11:40与08:12:01是文档门禁在收尾重测里的一红一绿，08:26:09是收尾脚本第一次崩溃的console归档时刻），盘上没有更早起始时刻的产物，本段不宣称更早窗口。文档门禁六遍里红过三遍：把`AddOutbox`按整个store包数却要求4（日志被后一遍覆盖、没留下，按疏失登记）、把裸串07:21整体禁止、以及收尾重测才抓到的「只禁止完整日期形态仍然过宽」——第三遍的成因是记录更正本身的句子必须能写出被推翻的那个串，断言于是收紧成「每一处出现都必须在那一行里被推翻」并把检查文件从3份增到5份；这三处修的都是脚本，没有放松任何断言。盘上第四份保留的失败是收尾脚本自己：它把state.json里的字符串状态`task.verification`当数组push，在两处HANDOFF纠正落盘之后、写state.json之前抛异常而死（trace留在`h07g7a-close-first-attempt-crashed.txt`），state.json、两份指纹记录与台账都没被它碰过；push删掉（每段的验收结论本来就走`task.evidence`四条）、两句纠正按原锚点还原之后重跑才留下本段记录。本段还抓出并更正了自己写下的一处不实：契约与playbook那句落地时刻「2026-10-11 07:21」既不是任何文件的mtime也不是任何一道门禁的时刻，按mtime实测是07:14:21（journal）／07:14:42（rename）／07:29:49（identity.go最后一次注释更正），所有引用已改成本来就存在的07:14；同一处自审把源码指纹记录里的`gate_window`换成盘上可辩护的采集窗口并重跑记录器，2389＋233个哈希与第一份记录差异0。测试先行的两轮红（`entry_id`读到空、0036守卫）没有逐份留档，按疏失登记而不补写。`-race`本机不可用（cgo需gcc），本段不声称竞态证据。共享运行库仍是schema版本39且0040—0043都未在那里应用；本段未起停`scripts/dev.ps1`/`dev-stop.ps1`、未触碰`%TEMP%\\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），这一段由存储回归与文档门禁证明而不是由任何运行时行为证明；凡依赖跨平台语义的条款（大小写折叠、`CON`一类保留名、链接位置）此刻只有Windows/NTFS实测背景。下一步顺序：先定夺契约第8条缺口（410还是404）→service八个方法→`routes_project_files.go`＋十六进制`parseIfMatch`→web3的zod与契约测试；登记扫描须先于真实包验收完成。H07第七段·上不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01、H02四段、H03与H07前五段各自验收仍pending，H04需用户当轮明示才开工。无提交或推送、未编辑任何已应用迁移、未新增依赖、未reset/clean或广泛stage他人既有改动，`pack-44a01868d84cd1248352802b`与原导入备份保留。';

state.repository.working_tree_fingerprint = newFp;
state.repository.status_porcelain = lines;
state.repository.staged_paths = [];
state.repository.structure = state.repository.structure.replace(structOld, '当前代码 schema 43（0043为上一段新增，实测0001—0043连续无缺号；H07第七段·上未新增任何migration）');
state.next_session.recommended_item = 'task-9e6b402b';
state.next_session.first_action = '目标active，本轮交付H07第七段·上（写入路径铸造`entry_id`、移动只搬运、`store/project_file_identity.go`给出五个寻址与目录登记端口＋两个ID生成器；无新migration、无端点、无调用者；台账25行里16道pass/fail门禁全部exit=0，43条文档锚点全命中）。上一段交付H07第六段（契约前置存储：migration 0043、`DirectoryPage.Total`、`CountPendingProjectFileChanges`；33道门禁exit=0）。正式继续时先读resourcefs-agent-playbook第0—6节与H07小节的**七段**实施状态、`docs/active/api/project-files.md`的「已知缺口」第8条（410`project_file_gone`今天不可达：删除会连带删掉带ID的条目行，而0041的删除意图按path/path_key记账，service手里只有ID）——**这一条必须在写service之前定夺**，以及`docs/active/issues/backend-project-filesystem-progress.md`末尾那条更正链（`2026-10-11 07:21`是被推翻的落地时刻，实测07:14）。然后按契约给的依赖顺序推进第5—7条：service八个方法（每个都经`openBoundProject`取得并关闭项目，用`DomainError`翻译四个新哨兵而不是往`writeHTTPError`的大switch里加case）→`routes_project_files.go`注册八条并新增十六进制指纹版`parseIfMatch`→web3的`src/api/projectFiles.ts`补zod schema、夹具与一条`*-contract.test.mjs`；每条端点以契约错误表验收，包括「同键不同载荷」与「名字已占用vs在途意图」两组极易混为一谈的情形。与它并行但必须先于真实包验收完成的是登记扫描（`project_file_directories`仍是空表、07:14之前登记的行`entry_id`仍是`NULL`）。禁止新增migration以绕开契约、禁止编辑已应用迁移、禁止起停共享栈或触碰`%TEMP%\\mpack-data`（那需要用户当轮明示）。';
if (!state.next_session.read_first.includes(hist)) {
  const i = state.next_session.read_first.findIndex((f) => f.endsWith('backend-project-filesystem-progress.md'));
  state.next_session.read_first.splice(i + 1, 0, hist, ev + '/h07g7a-gates-summary.json');
}

const failure = results.find((r) => !r.pass);
if (failure) {
  console.log('REFUSING TO WRITE state.json — first failing assertion: ' + failure.name + ' :: ' + failure.detail);
  fs.writeFileSync(E(ev + '/h07g7a-post-checkpoint-verification-broken-first-attempt.json'), JSON.stringify({ timestamp: hk(), assertions: results }, null, 2) + '\n');
  process.exit(1);
}

const outText = JSON.stringify(state, null, 2).replace(/\n/g, '\r\n') + '\r\n';
fs.writeFileSync(E(stateRel), outText, 'utf8');
const backRaw = fs.readFileSync(E(stateRel), 'utf8');
const back = JSON.parse(backRaw);
const reTask = back.tasks.find((t) => t.id === 'task-9e6b402b');
check(backRaw === outText && JSON.stringify(JSON.parse(backRaw), null, 2).replace(/\n/g, '\r\n') + '\r\n' === backRaw, 'state.json re-read from disk round-trips byte exactly', `chars=${backRaw.length}`);
check(back.checkpoint.id === 'cp-2026-10-11-h07-entry-identity-ports' && reTask.evidence.length === evidenceBefore + 4 && reTask.related_files.length === relBefore + addedRel.length && back.repository.working_tree_fingerprint === newFp && back.repository.status_porcelain.length === lines.length && back.repository.staged_paths.length === 0 && !back.repository.structure.includes(structOld), 'the new state carries this segment', `checkpoint=${back.checkpoint.id} evidence=${evidenceBefore}->${reTask.evidence.length} related=${relBefore}->${reTask.related_files.length} porcelain=${lines.length}`);
check(fpFrom(back.repository.status_porcelain) === back.repository.working_tree_fingerprint, 'the newly written fingerprint is reproducible from the newly registered porcelain list', 'same function, same data');

const record = {
  round: 'h07g7a',
  scope: 'H07 slice seven (store half): entry_id minted on the write path, rename carries it, five addressing/registration ports',
  timestamp: hk(),
  timezone: 'Asia/Hong_Kong',
  read_only_against_code_tree: true,
  writes: ['docs/active/project-state/state.json', ev + '/h07g7a-post-checkpoint-verification.json', 'docs/active/project-state/HANDOFF.md (two anchor-checked wording corrections)'],
  assertions: results,
  assertion_count: results.length,
  failed: results.filter((r) => !r.pass).length,
  evidence_inventory_before_this_record: before,
  ledger: { rows: rows.length, command: cmdRows.length, assertion: asRows.length, exit_zero: exitZero.length, snapshots: snapshots.length, preserved_failures: preserved.map((r) => `${r.name}=${r.exit}`) },
  fingerprints: {
    backend: { recorded: be.rec.source_count, re_verified_paths: be.count, missing: be.missing.length, hash_mismatches: be.differ.length, live_tree: be.live, added_vs_h07f: dAdded, changed_vs_h07f: dChanged, unexplained_vs_h07f: unexplained },
    frontend: { recorded: fe.rec.source_count, missing: fe.missing.length, hash_mismatches: fe.differ.length, live_tree: fe.live, delta_vs_h07f: feDelta },
  },
  doc_gate_rerun: { exit: gateExit, tally: gt.slice(1).map(Number) },
  focused_counts: { store_pass: storePass, store_fail: storeFail, store_skip: storeSkip, backend_ok: beOk, backend_fail: beFail, module_ok: 2, web3_pass: wPass, web3_fail: wFail },
  absences_measured_now: { httpapi_go_files: httpapiGo.length, httpapi_files_with_project_files_literal: httpWithLiteral.length, routes_project_files_exists: fs.existsSync(E('apps/server/internal/store/routes_project_files.go')), web3_projectFiles_ts_exists: fs.existsSync(E('apps/web3/src/api/projectFiles.ts')) },
  applied_migrations: { count: migFiles.length, files: migFiles, hash_drift: drift, newest_applied_mtime_utc: new Date(newestApplied).toISOString(), migration_0043_mtime_utc: new Date(when43).toISOString() },
  code_files_later_than_first_gate: lateCode,
  first_gate_capture: hk(firstCapture),
  shared_database: shared,
  stamp_alignment: stamps,
  documentation_chain: { progress_bullet_07_33_50: prog.includes('2026-10-11 07:33:50'), playbook_slice_seven: play.includes('第七段'), handoff_section: hand.includes('当前实施会话 · 2026-10-11 07:33:50'), history_report: hist, unresolved_links_in_new_report: newDocLinks },
  worktree: { staged: staged.length, porcelain_lines: lines.length, head, branch, added_since_registered: added.length, added_list: added, gone_since_registered: gone, unexplained_added: unexplainedAdd },
  state_written: { checkpoint_id: state.checkpoint.id, evidence_before: evidenceBefore, evidence_after: task.evidence.length, related_before: relBefore, related_after: task.related_files.length, task_verification_status: task.verification, chars: outText.length },
  run_history: 'this script ran twice. The first run applied the two HANDOFF wording corrections and then threw a TypeError on `task.verification.push(...)` — that field is a string status in state.json, not a list — so it died before writing state.json, before writing this record, and without touching the ledger or either fingerprint record. The push was deleted (each segment keeps its verification claim in task.evidence), the two corrected sentences were restored to their original anchors by hand, and this record is the output of the second, complete run',
  porcelain_scope_note: 'h07g7a-close-console.txt existed when the worktree was measured (the shell created it before node started), so it is one of the counted added lines; this record is not, and the two HANDOFF wording corrections add no path',
};
fs.writeFileSync(E(ev + '/h07g7a-post-checkpoint-verification.json'), JSON.stringify(record, null, 2) + '\n');
console.log(JSON.stringify({ assertions: record.assertion_count, failed: record.failed, doc_gate: record.doc_gate_rerun, evidence: record.state_written.evidence_after, related: record.state_written.related_after, porcelain: record.worktree.porcelain_lines, added: record.worktree.added_since_registered, unexplained_added: record.worktree.unexplained_added.length, checkpoint: record.state_written.checkpoint_id }, null, 1));
console.log('DONE');

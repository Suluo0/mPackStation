// H07 slice seven (contract 前置第 5 条): the addendum. The closing verifier already wrote state.json, and the
// four live documents were edited once more after it ran — to register that the close itself refused twice.
// This script re-measures the tree against those later edits, checks that the numbers the close wrote into its
// own claim are the numbers its record carries (a claim and a record that disagree is exactly what this round is
// supposed to catch), re-runs the ledger so the doc-gate row reflects the final tree, and pushes exactly one
// more evidence entry.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7c-post-close-addendum.mjs
//
// Read-only against the code tree: no build, no test, no database opened, nothing staged.
import crypto from 'node:crypto';
import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const ev = 'docs/active/tests/evidence/resourcefs-2026-10-11';
const E = (rel) => path.join(root, rel.replace(/\//g, path.sep));
const read = (rel) => fs.readFileSync(E(rel), 'utf8');
const jread = (rel) => JSON.parse(read(rel));
const hk = (ms) => new Date((ms === undefined ? Date.now() : ms) + 8 * 3600e3).toISOString().replace('T', ' ').slice(0, 19);
const sha256 = (buf) => crypto.createHash('sha256').update(buf).digest('hex');
const upper = (buf) => sha256(buf).toUpperCase();
const fpFrom = (lines) => 'sha256:' + sha256(Buffer.from(lines.join('\n'), 'utf8'));
const lastExit = (text) => { const all = [...text.matchAll(/^exit=(-?\d+)[ \t]*$/gm)]; return all.length ? Number(all[all.length - 1][1]) : null; };

const results = [];
const check = (cond, name, detail) => results.push({ pass: !!cond, name, detail });

const close = jread(ev + '/h07g7c-post-checkpoint-verification.json');
const DECLARED = ['apps/server/internal/service/project_file_service.go', 'apps/server/internal/service/project_file_service_test.go',
  'apps/server/internal/store/project_file_service_ports_test.go', 'apps/server/internal/store/project_file_journal.go',
  'apps/server/internal/store/project_file_identity.go'];
const REPORT = 'docs/active/project-state/history/2026-10-11-h07-service-project-file-methods-session-summary.md';
const DOCS = ['docs/active/api/project-files.md', 'docs/active/architecture/resourcefs-agent-playbook.md',
  'docs/active/issues/backend-project-filesystem-progress.md', 'docs/active/project-state/HANDOFF.md', REPORT];

// ------------------------------------------------------------------- the code tree has not moved since
const prune = new Set(['node_modules', 'dist', '.git', '.vite', 'coverage', '.turbo', '.next', 'build']);
function walk(dir) {
  const out = [];
  for (const entry of fs.readdirSync(E(dir), { withFileTypes: true })) {
    if (entry.isDirectory()) { if (!prune.has(entry.name)) out.push(...walk(path.posix.join(dir, entry.name))); continue; }
    if (entry.isFile()) out.push(dir + '/' + entry.name);
  }
  return out;
}
const be = jread(ev + '/h07g7c-backend-verification.json');
const fe = jread(ev + '/h07g7c-frontend-verification.json');
const reHash = (rec, base) => Object.entries(rec.source_hashes).filter(([k, v]) => {
  try { return upper(fs.readFileSync(base ? path.join(E(base), k.replace(/\\/g, path.sep)) : E(k.replace(/\\/g, path.sep)))) !== v; } catch { return true; }
}).map(([k]) => k);
const beMoved = reHash(be, null), feMoved = reHash(fe, 'apps/web3');
check(beMoved.length === 0 && feMoved.length === 0, 'every path in both fingerprint records still hashes to what the close measured',
  `backend=${Object.keys(be.source_hashes).length} paths moved=${beMoved.length}; frontend=${Object.keys(fe.source_hashes).length} moved=${feMoved.length}`);
const liveBe = ['modules/resourcefs', 'third_party/regexp2', 'apps/server'].flatMap(walk).length;
const liveFe = walk('apps/web3').filter((f) => !f.endsWith('.tsbuildinfo')).length;
check(liveBe === close.fingerprints.backend.live_selection && liveFe === close.fingerprints.frontend.live_selection,
  'the tree still selects the same two file counts the close recorded', `backend=${liveBe}/${close.fingerprints.backend.live_selection} frontend=${liveFe}/${close.fingerprints.frontend.live_selection}`);

// ------------------------------------------------------------------ state.json, as the close left it
const stateRel = 'docs/active/project-state/state.json';
const stateText = read(stateRel);
const state = JSON.parse(stateText);
check(JSON.stringify(state, null, 2).replace(/\n/g, '\r\n') + '\r\n' === stateText,
  'state.json written by the close still round-trips byte exactly', `chars=${stateText.length}`);
check(state.checkpoint.id === 'cp-2026-10-11-h07-service-project-file-methods', 'the checkpoint the close claims is the one on disk',
  `id=${state.checkpoint.id}`);
const task = state.tasks.find((t) => t.id === 'task-9e6b402b');
check(task.evidence.length === close.state_written.evidence && task.related_files.length === close.state_written.related_files
  && task.verification === 'partial', 'the carrier task holds exactly what the close wrote and stays partial',
  `evidence=${task.evidence.length} related=${task.related_files.length} verification=${JSON.stringify(task.verification)}`);

// The four entries the close pushed are read back and every figure it interpolated into its own claim is
// looked for in the claim text — a claim that drifted from the record would fail here, not in review.
const pushed = task.evidence.slice(close.state_written.evidence - 4);
const claimClose = (pushed.find((e) => e.source.endsWith('h07g7c-post-checkpoint-verification.json')) || {}).claim || '';
const registeredByClose = Number((((close.assertions.find((r) => r.name.startsWith('the worktree delta is measured against')) || {}).detail || '').match(/registered=(\d+)/) || [])[1]);
const FIGURES = [['porcelain `-uall`现在', close.worktree.porcelain_lines, '行'], ['登记的那', registeredByClose, '行清单'],
  ['新增', close.worktree.added_since_registered, '条'], ['消失', close.worktree.disappeared.length, '条'],
  ['其中', close.worktree.own_segment, '条属于本段'], ['另', close.worktree.prior_segment_writes.length, '条是上一段'],
  ['外人写进来的', close.worktree.foreign_added.length, '条'], ['快照的', close.worktree.battery_snapshot_lines, '行净增'],
  ['净增', close.worktree.grew_since_battery, '行']];
const missingFigures = FIGURES.filter(([pre, n, post]) => !claimClose.includes(`${pre}${n}${post}`))
  .map(([pre, n, post]) => `${pre}${n}${post}`);
check(pushed.length === 4 && missingFigures.length === 0 && registeredByClose === 3196,
  'the close wrote four entries and all nine worktree figures in its claim match its own record, with the registered line count read out of the claim rather than hardcoded here',
  `entries=${pushed.length} checked=${FIGURES.length} mismatched=${missingFigures.join(' | ') || 'none'} registered_read_from_claim=${registeredByClose}`);
const structNew = 'H07第七段·下之二未新增任何migration';
check(state.repository.structure.includes(structNew) && !state.repository.structure.includes('0044为本段新增'),
  'the structure sentence the close corrected is corrected on disk', `new=${state.repository.structure.includes(structNew)}`);
check(state.next_session.read_first.includes(REPORT) && state.next_session.read_first.includes(ev + '/h07g7c-gates-summary.json')
  && state.next_session.read_first.includes(ev + '/h07g7c-post-checkpoint-verification.json'),
  'the three files this round added to read_first are there', `read_first=${state.next_session.read_first.length}`);

// ------------------------------------------------------- the worktree, from the close's snapshot to now
const pathOf = (l) => { const body = l.slice(3); const arrow = body.lastIndexOf(' -> '); return arrow === -1 ? body : body.slice(arrow + 4); };
const wlines = execFileSync('git', ['status', '--porcelain', '-uall'], { cwd: root, encoding: 'utf8', maxBuffer: 1 << 28 })
  .split(/\r?\n/).filter((l) => l.length > 0);
const registered = state.repository.status_porcelain.map(pathOf);
const nowPaths = wlines.map(pathOf);
const addedNow = nowPaths.filter((p) => !new Set(registered).has(p));
const goneNow = registered.filter((p) => !new Set(nowPaths).has(p));
const SELF = [`${ev}/h07g7c-post-checkpoint-verification.json`, `${ev}/h07g7c-post-close-addendum.mjs`,
  `${ev}/h07g7c-post-close-addendum.json`, `${ev}/h07g7c-post-close-addendum-console.txt`,
  `${ev}/h07g7c-post-close-addendum-refused.json`, `${ev}/h07g7c-gates-summary-selfcheck-caught-own-output.txt`];
const unowned = addedNow.filter((p) => !SELF.includes(p));
// The close diffed against the 3196 lines the *previous* segment registered and measured 3253 lines now; the
// list state.json carries here is that 3253, so the two figures have to meet — checked rather than assumed.
const closeRegisteredItself = registered.length === close.worktree.porcelain_lines;
check(fpFrom(state.repository.status_porcelain) === state.repository.working_tree_fingerprint
  && unowned.length === 0 && goneNow.length === 0 && closeRegisteredItself,
  'the registered list is still reproducible, holds exactly the porcelain the close measured, nothing disappeared, and every file added since the close is named',
  `registered=${registered.length} close_measured=${close.worktree.porcelain_lines} now=${nowPaths.length} added_since_close=${addedNow.length} unowned=${unowned.join(',') || 'none'} gone=${goneNow.length} added=${addedNow.join(',')}`);
// The close's own detail for this delta printed `distinct_now=undefined`: the assertion asked a Set for
// `.length` instead of `.size`, so that one field in the record carries no information. Re-measured here.
const closeDeltaDetail = (close.assertions.find((r) => r.name.startsWith('the worktree delta is measured against')) || {}).detail || '';
const distinctNow = new Set(nowPaths).size;
const distinctRegistered = new Set(registered).size;
check(closeDeltaDetail.includes('distinct_now=undefined') && distinctNow === nowPaths.length
  && distinctRegistered === registered.length && nowPaths.length === distinctRegistered + addedNow.length,
  'the close left one detail field unreadable, so the no-duplicate arithmetic is recomputed here instead of quoted from it',
  `close_field=${(closeDeltaDetail.match(/distinct_now=\S+/) || ['absent'])[0]} distinct_now=${distinctNow} lines=${nowPaths.length} distinct_registered=${distinctRegistered} added=${addedNow.length}`);
const staged = execFileSync('git', ['diff', '--cached', '--name-only'], { cwd: root, encoding: 'utf8' }).split(/\r?\n/).filter(Boolean);
const head = execFileSync('git', ['rev-parse', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
check(staged.length === 0 && head === close.worktree.head, 'nothing was staged and HEAD is where the close found it',
  `staged=${staged.length} head=${head.slice(0, 7)}`);

// --------------------------------------------------- the ledger re-runs so the doc row sees the final tree
const led = spawnSync(process.execPath, [E(ev + '/h07g7c-gates-summary.mjs')], { cwd: root, encoding: 'utf8', maxBuffer: 1 << 28 });
const ledOut = `${led.stdout ?? ''}${led.stderr ?? ''}`;
const ledger = jread(ev + '/h07g7c-gates-summary.json');
const kinds = ledger.rows.reduce((a, r) => ((a[r.kind] = (a[r.kind] || 0) + 1), a), {});
check(led.status === 0 && ledger.rows.length === 30 && kinds.command === 20 && kinds.snapshot === 3 && kinds.preserved === 4 && kinds.assertions === 3,
  'the ledger re-assembled from disk after the final document edits and still classifies 30 rows as 20/3/4/3',
  `exit=${led.status} rows=${ledger.rows.length} :: ${ledOut.split(/\r?\n/)[0] || ''}`.slice(0, 400));
const docRow = ledger.rows.find((r) => r.log === 'h07g7c-doc-anchors.txt');
const gateExit = lastExit(read(ev + '/h07g7c-doc-anchors.txt'));
const gateCounts = (read(ev + '/h07g7c-doc-anchors.txt').match(/total=(\d+) pass=(\d+) fail=(\d+)/) || []).slice(1).map(Number);
check(docRow && docRow.exit === 0 && gateExit === 0 && gateCounts.length === 3 && gateCounts[0] === 79 && gateCounts[1] === gateCounts[0] && gateCounts[2] === 0,
  'the documentation gate, re-run after the last document edit, is green on the tree as it now stands, and the three counts read out of its log are really three — this check first asked for a fourth and refused on it',
  `row_exit=${docRow && docRow.exit} log_exit=${gateExit} counts_read=${gateCounts.length} total=${gateCounts[0]} pass=${gateCounts[1]} fail=${gateCounts[2]}`);
const drifted = ledger.rows.filter((r) => r.log && r.exit !== lastExit(read(ev + '/' + r.log))).map((r) => r.name);
check(drifted.length === 0, 'each of the 27 logged rows still agrees with the exit marker in its own log', `drifted=${drifted.join(',') || 'none'}`);

// -------------------------------------------------------------------- the document chain, one more time
const gateLogMs = fs.statSync(E(ev + '/h07g7c-doc-anchors.txt')).mtimeMs;
const docsAfterGate = DOCS.filter((f) => fs.statSync(E(f)).mtimeMs > gateLogMs);
check(docsAfterGate.length === 0, 'no live document is newer than the gate run that just read all of them',
  `gate=${hk(gateLogMs)} later=${docsAfterGate.length}`);
const BANNED = ['一道一道', '不是一份电池'];
const RETRACT = ['不再成立', '作废', '那句', '推翻', '已被本段', '前几轮'];
const staleIn = (rel) => {
  const L = read(rel).split(/\r?\n/);
  let w;
  if (rel.endsWith('HANDOFF.md')) { const a = L.findIndex((l) => l.startsWith('## 当前实施会话')); const b = L.findIndex((l, i) => i > a && l.startsWith('## ')); w = L.slice(a, b < 0 ? L.length : b); }
  else if (rel === REPORT) w = L;
  else if (rel.includes('playbook')) w = L.filter((l) => l.startsWith('**2026-10-11 实施状态（第七段·下之二'));
  else w = L.filter((l) => l.startsWith('- 2026-10-11 11:25:05') || l.startsWith('**门禁与脚本自己的毛病。**'));
  return { windows: w.length, arith: w.some((l) => l.includes('30行＝27行') || l.includes('30 行＝27 行')),
    stale: w.filter((l) => BANNED.some((b) => l.includes(b)) && !RETRACT.some((r) => l.includes(r))).length };
};
const chain = DOCS.filter((f) => !f.endsWith('project-files.md')).map((f) => ({ file: path.basename(f), ...staleIn(f) }));
check(chain.every((r) => r.arith && r.stale === 0), 'all four relay documents still state the ledger arithmetic in their own window and name the superseded model only inside a retraction',
  chain.map((r) => `${r.file}(arith=${r.arith},stale=${r.stale})`).join(' '));
function unresolvedLinks(rel) {
  const text = read(rel); const dir = path.posix.dirname(rel); const out = [];
  for (const m of text.matchAll(/\]\((?!https?:)([^)\s#]+)(?:#[^)\s]*)?\)/g)) {
    const target = path.posix.normalize(path.posix.join(dir, m[1]));
    if (!fs.existsSync(E(target))) out.push(m[1]);
  }
  return out;
}
const links = unresolvedLinks(REPORT);
check(links.length === 0, 'every relative link in this segment report still resolves after the edits', `unresolved=${links.join(',') || 'none'}`);

// The close recorded its own anchor table; re-locate the eight methods and the two judgements in the tree and
// compare against what the close wrote, rather than trusting either of them. One regex per anchor, because the
// first version of this passed a single alternation to lineOf and so could only ever find the earliest of the
// nine signatures — eight recorded lines were reported as missing by a check that was measuring itself.
const lineOf = (rel, re) => { const l = read(rel).split(/\r?\n/).map((s, i) => [i + 1, s]).find(([, s]) => re.test(s)); return l ? l[0] : -1; };
const M = (n) => new RegExp('func \\(a \\*API\\) ' + n + '\\(');
const ANCHOR_RES = {
  'project_file_service.go': [M('ListProjectFiles'), M('GetProjectFile'), M('ReadProjectFileContent'), M('CreateProjectFile'),
    M('SaveProjectFile'), M('MoveProjectFile'), M('DeleteProjectFile'), M('ListProjectFileChanges'), M('projectFileEntry'), /Status: 410/],
  'project_file_journal.go': [/func \(j \*ProjectFileJournal\) UnfinishedPathsOn\(/],
  'project_file_identity.go': [/func \(r \*Repository\) ProjectFileDirectoryByOrigin\(/],
};
const anchorLines = new Set(close.code_anchors.map((a) => `${a.file}:${a.line}`));
const located = Object.entries(ANCHOR_RES).flatMap(([file, res]) => res.map((re) => `${file}:${lineOf(DECLARED.find((f) => f.endsWith(file)), re)}`));
const unlocated = located.filter((k) => !anchorLines.has(k));
const anchorMisses = close.code_anchors.filter((a) => !located.includes(`${a.file}:${a.line}`) || a.measured !== a.line).map((a) => `${a.file}:${a.line}`);
const regexCount = Object.values(ANCHOR_RES).reduce((n, r) => n + r.length, 0);
check(anchorMisses.length === 0 && unlocated.length === 0 && close.code_anchors.length === 12 && regexCount === 12,
  'the 12 anchors the close recorded sit on 12 lines that each carry exactly one of these patterns, in both directions',
  `anchors=${close.code_anchors.length} patterns=${regexCount} missed=${anchorMisses.join(',') || 'none'} patterns_off_record=${unlocated.join(',') || 'none'}`);

// Absences the next two preconditions depend on, measured again.
const httpapiGo = walk('apps/server/internal/httpapi').filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'));
const routesAll = httpapiGo.reduce((n, f) => n + (read(f).match(/mux\.HandleFunc/g) || []).length, 0);
const routesPF = httpapiGo.reduce((n, f) => n + (read(f).match(/mux\.HandleFunc\([^)]*project-files/g) || []).length, 0);
check(!fs.existsSync(E('apps/server/internal/httpapi/routes_project_files.go')) && !fs.existsSync(E('apps/web3/src/api/projectFiles.ts'))
  && httpapiGo.filter((f) => read(f).includes('project-files')).length === 0 && routesAll === 137 && routesPF === 0,
  'precondition 6 and 7 are still unwritten, so the next session starts exactly where this one stopped',
  `routes=${routesAll} project_files_routes=${routesPF} literal_files=${httpapiGo.filter((f) => read(f).includes('project-files')).length}`);

const sharedDb = path.join(process.env.TEMP || '', 'mpack-data', 'mpackstation.db');
const st = fs.statSync(sharedDb);
check(st.size === close.shared_database.size && st.mtime.toISOString() === close.shared_database.mtime,
  'the shared development database is still the bytes the close recorded (stat only, never opened)',
  `size=${st.size} mtime=${st.mtime.toISOString()}`);

// ---------------------------------------------------------------------- one more evidence entry
const bt = (s) => '`' + s + '`';
const W = close.worktree;
const reEvidenceAfter = task.evidence.length + 1;
const claim = `H07第七段·下之二收尾之后的补记（本条就是它写的）：收尾脚本${bt('h07g7c-close.mjs')}写下上面那四条证据之后，本段又改了四份活文档去登记它自己两遍的红，所以这里按盘重测而不是引用收尾那一刻的结论。代码树未动：两份源码指纹记录里${Object.keys(be.source_hashes).length}＋${Object.keys(fe.source_hashes).length}个路径逐个重新打开求哈希，漂移${beMoved.length + feMoved.length}；按记录自己的选取规则当场重算仍是${liveBe}／${liveFe}。${bt('state.json')}仍逐字节往返一致，checkpoint是${close.state_written.checkpoint}，载体任务证据${reEvidenceAfter}条、related_files ${task.related_files.length}条、验收状态仍是${JSON.stringify(task.verification)}。收尾那条主张里的${FIGURES.length}个工作树数字（porcelain现在${W.porcelain_lines}行、登记的${registeredByClose}行、新增${W.added_since_registered}、本段${W.own_segment}、上一段收尾之后${W.prior_segment_writes.length}、外人${W.foreign_added.length}、消失${W.disappeared.length}、电池快照${W.battery_snapshot_lines}行、净增${W.grew_since_battery}行）逐个在那句文本里找回来、与它自己那份记录的字段一致，对不上${FIGURES.length - missingFigures.length}处——本轮新加的这条检查针对的就是「一份记录与它自己的主张各说各话」。工作树比收尾登记时多出的只有收尾自己那份记录与本补记这一系（逐条点名，未认领${unowned.length}条、消失${goneNow.length}条），而${bt('state.json')}此刻登记的正是收尾当场测到的${W.porcelain_lines}行；staged仍是${staged.length}、HEAD是${W.head.slice(0, 7)}。收尾那条工作树断言的detail里有一格印成${bt('distinct_now=undefined')}：那一行的条件问Set取size（判据本身没错），但detail问同一个Set取length，于是记录里那一格什么都不说，所以「无重复」这条算术在这里重算一遍（distinct_now=${distinctNow}＝行数${nowPaths.length}、distinct_registered=${distinctRegistered}＝登记清单${registered.length}条）。这是本轮第9处脚本自身的毛病，登记的是一格读数而不是任何标准。本补记自己第一遍也拒写过一次：文档门禁那条断言从日志里读出三个数（total、pass、fail）却去问第四个下标，${bt('gateCounts[3]')}永远是undefined，于是79/79全绿的门禁被它读成不绿（原件${bt('h07g7c-post-close-addendum-refused.json')}）；改的那一个下标把它顺带补成「读出的确实是三个数、pass等于total」，这是本轮第10处脚本自身的毛病，同样没有松开任何一条标准。第二遍也拒了一次：那条重新定位锚点的断言把九个方法名塞进一条alternation再交给只回第一处命中的${bt('lineOf')}，于是${bt('projectFileEntry')}所在的170行把其余八个都遮掉，报出8条「锚点未命中」——它量的是自己那条检查而不是树（原件${bt('h07g7c-post-close-addendum-refused.json')}）。改成一条锚点一条正则，并双向断言：12条正则各自所在的行必须都在记录里，记录里的12行也必须各有正则命中，这是本轮第11处脚本自身的毛病。两遍的refused与console都写在同一个名字上、后一遍覆盖前一遍，所以第一遍那条只能在主张里按名字与读数留下说法，盘上留下的是第二遍的原件。台账${bt('h07g7c-gates-summary.mjs')}在这里重跑一遍仍是${ledger.rows.length}行＝${kinds.command}道exit=0＋${kinds.snapshot}行快照＋${kinds.preserved}行保留的失败原件＋${kinds.assertions}行按已落盘记录求值的断言，每行exit与各自日志里lone的${bt('exit=N')}标记重新比对、漂移${drifted.length}；文档门禁在最后一笔文档改动之后重跑，${gateCounts[1]}/${gateCounts[0]}全绿（${bt('h07g7c-doc-anchors.txt')}，exit=${gateExit}），此刻没有任何一份活文档晚于这一次读取（晚于它的${docsAfterGate.length}份）。四份接力文档各自本段那一段里仍找得到「30行＝27行」这句算术，被本段推翻的旧执行模型只出现在带着推翻字样的句子里（陈旧主张${chain.reduce((n, r) => n + r.stale, 0)}处）。收尾记录里那${close.code_anchors.length}条锚点在树里重新定位，未命中${anchorMisses.length}条。第6、7条的前置仍然不存在（${bt('routes_project_files.go')}与${bt('apps/web3/src/api/projectFiles.ts')}都不在树上，${routesAll}条${bt('mux.HandleFunc')}里含project-files的${routesPF}条）。共享开发库仍只${bt('stat')}：size ${st.size}、mtime ${st.mtime.toISOString()}，与收尾记录一致，未打开、未迁移、未写。本补记对代码树只读，写出的只有${bt('state.json')}里这一条证据、${bt('read_first')}的一处追加与本记录；它没有把任何任务的验收状态改成通过。`;
task.evidence.push({ type: 'validation', level: 'observed', claim, source: ev + '/h07g7c-post-close-addendum.json' });
const readFirst = ev + '/h07g7c-post-close-addendum.json';
if (!state.next_session.read_first.includes(readFirst)) state.next_session.read_first.push(readFirst);
state.repository.working_tree_fingerprint = fpFrom(wlines);
state.repository.status_porcelain = wlines;
state.repository.staged_paths = [];
state.checkpoint.updated_at = new Date().toISOString();

const failure = results.find((r) => !r.pass);
if (failure) {
  console.log('REFUSING TO WRITE state.json — first failing assertion: ' + failure.name + ' :: ' + failure.detail);
  fs.writeFileSync(E(ev + '/h07g7c-post-close-addendum-refused.json'), JSON.stringify({ timestamp: hk(), failed_first: failure, assertions: results }, null, 2) + '\n');
  process.exit(1);
}
fs.writeFileSync(E(stateRel), JSON.stringify(state, null, 2).replace(/\n/g, '\r\n') + '\r\n', 'utf8');
const back = JSON.parse(read(stateRel));
const reTask = back.tasks.find((t) => t.id === 'task-9e6b402b');
const record = {
  round: 'h07g7c',
  scope: 'post-close addendum: re-measured after the close wrote state.json and after the four documents were edited again to register its two refusal passes',
  timestamp: hk(), timezone: 'Asia/Hong_Kong', read_only_against_code_tree: true,
  writes: [stateRel, ev + '/h07g7c-post-close-addendum.json'],
  assertion_count: results.length, failed: results.filter((r) => !r.pass).length, assertions: results,
  tree_replay: { backend_paths: Object.keys(be.source_hashes).length, backend_moved: beMoved.length, frontend_paths: Object.keys(fe.source_hashes).length, frontend_moved: feMoved.length, live_backend: liveBe, live_frontend: liveFe },
  state_as_left_by_the_close: { checkpoint: back.checkpoint.id, evidence: reTask.evidence.length, related_files: reTask.related_files.length, verification: reTask.verification, claim_figures_matched: FIGURES.length - missingFigures.length, claim_figures_checked: FIGURES.length, registered_lines_read_out_of_the_close_claim: registeredByClose, detail_field_hole: (closeDeltaDetail.match(/distinct_now=\S+/) || ['absent'])[0] },
  worktree_since_the_close: { registered_by_the_close: registered.length, close_measured_porcelain: W.porcelain_lines, distinct_registered: distinctRegistered, now: nowPaths.length, distinct_now: distinctNow, added: addedNow, unowned: unowned, disappeared: goneNow, staged: staged.length, head },
  ledger_rerun: { exit: led.status, rows: ledger.rows.length, kinds, first_line: ledOut.split(/\r?\n/)[0], exit_marker_drift: drifted.length },
  documentation_gate: { log: 'h07g7c-doc-anchors.txt', exit: gateExit, total: gateCounts[0], pass: gateCounts[1], fail: gateCounts[2], documents_newer_than_this_run: docsAfterGate },
  document_chain: chain, report_unresolved_links: links,
  anchors: { recorded: close.code_anchors.length, patterns: regexCount, missed: anchorMisses, patterns_off_the_record: unlocated },
  refusals: { passes_before_this_one: 2,
    first: 'the documentation-gate assertion indexed a fourth value out of a three-value slice, so gateCounts[3] was undefined and a 79/79 gate read as red',
    second: 'the anchor assertion passed one alternation to lineOf, which returns only the first match, so eight of the twelve recorded lines were reported as missing',
    overwritten: 'a refused pass writes state.json nothing, but its refused.json and its console capture share one name with the next pass, so only the latest original survives on disk' },
  absences: { mux_routes: routesAll, project_files_routes: routesPF, handler_file: fs.existsSync(E('apps/server/internal/httpapi/routes_project_files.go')), web3_client: fs.existsSync(E('apps/web3/src/api/projectFiles.ts')) },
  shared_database: { path: sharedDb, size: st.size, mtime: st.mtime.toISOString(), opened: false, migrated: false, written: false, matches_the_close_record: st.size === close.shared_database.size },
};
fs.writeFileSync(E(ev + '/h07g7c-post-close-addendum.json'), JSON.stringify(record, null, 2) + '\n');
console.log(`assertions=${results.length} failed=${record.failed} evidence=${reTask.evidence.length} related=${reTask.related_files.length} porcelain=${nowPaths.length} added_since_close=${addedNow.length} ledger_exit=${led.status} gate=${gateCounts[1]}/${gateCounts[0]} docs_after_gate=${docsAfterGate.length}`);
process.exit(record.failed === 0 ? 0 : 1);

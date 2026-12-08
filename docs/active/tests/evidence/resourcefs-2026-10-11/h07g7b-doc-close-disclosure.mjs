// H07 slice seven (contract half): the third documentation pass, and the only one that talks about the
// closing script itself. The close refused to write state.json five times before it landed, and every one
// of those five reds was a defect in its own measurement rather than a real violation — which is exactly
// the kind of thing this project's documents are not allowed to smooth over. Each replacement is anchored
// on a string that must occur exactly once, so a second run refuses to write instead of double-editing.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7b-doc-close-disclosure.mjs
//
// Line endings are untouched: every anchor and every replacement is inside a single line.
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const E = (rel) => path.join(root, rel.replace(/\//g, path.sep));
const PLAY = 'docs/active/architecture/resourcefs-agent-playbook.md';
const PROG = 'docs/active/issues/backend-project-filesystem-progress.md';
const HAND = 'docs/active/project-state/HANDOFF.md';
const REP = 'docs/active/project-state/history/2026-10-11-h07-delete-entry-tombstone-session-summary.md';

// The attribution sentence in all four documents. The close now requires a NAMED earlier round that
// actually holds the path's hash, so a sentence crediting 「各轮自己的 this_round_files」 describes a
// weaker test than the one that ran.
const ATTR = [
  [PLAY, '解释不了的 28 条逐条按各轮自己的 `this_round_files` 归属、归属不了 0 条',
    '解释不了的 28 条（改动 8＋新增 20）逐条归属到**具名**的更早一轮，而且认领的那一轮自己的记录里必须真的持有该路径的哈希，归属不了 0 条'],
  [PROG, '解释不了的28条**逐条按各轮自己的`this_round_files`归属、归属不了0条**',
    '解释不了的28条（改动8＋新增20）**逐条归属到具名的更早一轮，认领那一轮自己的记录必须真持有该路径的哈希、归属不了0条**'],
  [HAND, '解释不了的28条逐条按各轮自己的`this_round_files`归属、**归属不了0条**',
    '解释不了的28条（改动8＋新增20）逐条归属到**具名**的更早一轮，认领那一轮自己的记录必须真持有该路径的哈希、**归属不了0条**'],
  [REP, '解释不了的 28 条逐条按各轮自己的 `this_round_files` 归属、**归属不了 0 条**',
    '解释不了的 28 条（改动 8＋新增 20）逐条归属到**具名**的更早一轮，而且认领的那一轮自己的记录里必须真的持有该路径的哈希、**归属不了 0 条**'],
];

// The five refusals, in full, where the round's own report lives.
const REPORT_OLD = '它自己也是会被测出的东西，失败的那一遍照旧留档。';
const REPORT_NEW =
  '它自己也是会被测出的东西，而且这一遍测的是它自己：**收尾在写下 `state.json` 之前拒绝了五次**，五次红的都是它自己的测量，没有一处是靠放松断言过关的。'
  + '第一遍红在长程基线遗留的归属——它把归属依据手抄成 `h07g7a` 与 `h07f` 两轮记录的 `this_round_files`，于是 28 条里 20 条无人认领，而盘上本来就有能解释它们的记录：候选集改成两份证据目录里除本轮之外的全部后端指纹记录，同时把门槛提高而不是放低——某轮要认一条文件，它自己的 `source_hashes` 里就得真有那条路径，且报告里点名是哪一轮。'
  + '第二遍红在「保留的失败原件必须带自己真实的非零退出码」——那一份文档门禁红的日志里，一条断言的 `detail` 自己引用了一句「33 道门禁全部 `exit=0`」，而解析器取的是文件里**第一个** `exit=`，于是把失败原件读成了通过；改成只认独占一行、且取最后一处的 `exit=N` 标记。'
  + '第三遍红在本段代码落盘分钟这张表——它把 `project_file_delete.go` 写成 08:42:12、把 `project_file_identity.go` 写成 08:42:31，按盘实测 08:41:55 是前者（与 0044 同秒）、08:42:12 是后者，而 08:42:31 属于那个测试文件；表改正，并把测试一并登记，于是四个分钟变成五个分钟。'
  + '第四遍红在「五份文档都晚于时钟读数 08:57:56」——`docs/active/api/project-files.md` 于 08:51:42 写完，本来就不属于那份读数管得到的链；改成按两种时刻分别衡量：四份接力文档晚于该读数，契约晚于它所描述的那批代码（实测晚于 08:42:31）而早于该读数。'
  + '第五遍红在工作树归属——porcelain 每行前面是两个字符的状态列，而 `\\w+` 匹配不到未跟踪条目的 `??`，于是本段自己的迁移、测试与报告被当成了外人（4 条）；改成按固定宽度切掉状态列，登记侧与当前侧用同一个函数，重命名取 ` -> ` 右侧。'
  + '这五次每次都退出在写 `state.json` 之前，所以状态文件没有被半写过一次。要按疏失登记一句：这五份失败记录用的是同一个文件名 `h07g7b-post-checkpoint-verification-refused.json`，后一遍覆盖前一遍，盘上只剩最后一遍的完整断言表；控制台日志同样被 `tee` 覆盖了五次，本段只有这里是这么知道顺序的——不是从五份留档里读出来的。'
  + '最终那一遍 **41 条断言全部通过、0 条失败**（`../../tests/evidence/resourcefs-2026-10-11/h07g7b-close-console.txt`、exit=0），checkpoint 标识 `cp-2026-10-11-h07-delete-entry-tombstone`。';

const SHORT =
  '收尾脚本自己红了五遍才写下去，五遍红的都是它自己的测量：把长程基线遗留的归属依据手抄成两轮记录（28 条里 20 条无人认领，改成除本轮之外的全部后端指纹记录，并要求认领的那一轮自己持有该路径的哈希、报告里点名是哪一轮）、取退出码时读到日志里被某条断言引用的那句 `exit=0`（改成只认独占一行且取最后一处的 `exit=N` 标记）、把两个代码文件各自的落盘分钟记串了位（按盘实测改正，08:41:55 是 `project_file_delete.go`、08:42:12 是 `project_file_identity.go`，而 08:42:31 属于它的测试，四个分钟因此变成五个）、要求五份文档都晚于那个时钟读数（API 契约 08:51:42 写在读数之前，改按两种时刻分别衡量：四份接力文档晚于读数，契约晚于它描述的那批代码而早于读数）、以及用 `\\w+` 去切 porcelain 的状态列（切不掉未跟踪条目的 `??`，本段自己的迁移、测试与报告被说成外人；改成按固定宽度切列，两边同一个函数）。'
  + '每一次拒绝都发生在写 `state.json` 之前，状态文件没有被半写过。按疏失登记：五份失败记录同名、后一遍覆盖前一遍，盘上只剩最后一遍的完整断言表，控制台日志同样被覆盖了五次。最终那一遍 41 条断言 0 败（`h07g7b-close-console.txt`、exit=0）。';

const APPEND = [
  [PLAY, '因此这一段由存储回归与文档门禁证明，不由任何运行时行为证明；`-race` 本机不可用（cgo 需 gcc），本段不声称竞态证据；Linux/macOS 同样没有证据。',
    '因此这一段由存储回归与文档门禁证明，不由任何运行时行为证明；`-race` 本机不可用（cgo 需 gcc），本段不声称竞态证据；Linux/macOS 同样没有证据。' + SHORT],
  [PROG, '**H07第七段·下之一不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成。**',
    SHORT + '**H07第七段·下之一不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成。**'],
  [HAND, '前端**233**个文件相对两份基线改动／新增／移除全为0。',
    '前端**233**个文件相对两份基线改动／新增／移除全为0。' + SHORT],
];

const plan = [];
for (const [f, a, b] of ATTR) plan.push({ f, a, b, label: 'attribution wording' });
plan.push({ f: REP, a: REPORT_OLD, b: REPORT_NEW, label: 'report: the five refusals' });
for (const [f, a, b] of APPEND) plan.push({ f, a, b, label: 'append: the five refusals' });

const texts = new Map(plan.map((p) => [p.f, fs.readFileSync(E(p.f), 'utf8')]));
const results = [];
let blocked = false;
for (const p of plan) {
  const t = texts.get(p.f);
  const hits = t.split(p.a).length - 1;
  if (hits !== 1) {
    results.push({ pass: false, name: p.label + ' in ' + path.basename(p.f), detail: `anchor hit ${hits} times, expected exactly 1` });
    blocked = true;
    continue;
  }
  if (t.includes(p.b)) { results.push({ pass: false, name: p.label + ' in ' + path.basename(p.f), detail: 'replacement already present — refusing to double-edit' }); blocked = true; continue; }
  texts.set(p.f, t.replace(p.a, p.b));
  results.push({ pass: true, name: p.label + ' in ' + path.basename(p.f), detail: 'anchor hit once, rewritten' });
}
for (const r of results) console.log(`${r.pass ? 'PASS' : 'FAIL'}  ${r.name} :: ${r.detail}`);
if (blocked) { console.log('REFUSING TO WRITE — anchor problems: ' + results.filter((r) => !r.pass).length); process.exit(1); }
for (const [f, t] of texts) fs.writeFileSync(E(f), t, 'utf8');
console.log(`files_written=${texts.size}`);
for (const [f, t] of texts) console.log(`  ${path.basename(f)} chars=${t.length}`);

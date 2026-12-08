// One-off, second pass: the documentation gate produced a third kept red this round (it forbade the live
// relay section from quoting the very sentence it polices), so the kept-failure count went 3 -> 4 and the
// ledger arithmetic 24 -> 25. Every replacement must hit exactly once.
import fs from 'node:fs';

const PROG = 'docs/active/issues/backend-project-filesystem-progress.md';
const HAND = 'docs/active/project-state/HANDOFF.md';
const REP = 'docs/active/project-state/history/2026-10-11-h07-delete-entry-tombstone-session-summary.md';
const PLAY = 'docs/active/architecture/resourcefs-agent-playbook.md';

const FOURTH = '；四，同一条接力段检查是第三处的镜像：窗口收紧之后，本段要在接力段里引用那句被推翻的话来记录这次纠正，却被「这类字样一律不许出现」打死，于是改成按出现处判定——每一处提及必须在同一处文字里被推翻标记覆盖，裸一句「常量是43」照样打红（绿的那一遍在现状上实测mentions=1／unrefuted=0，一个永远不会红的断言不值得写进门禁），红原件留在';

const edits = [
  // ---- progress record
  { f: PROG, a: '、3行保留的失败原件（test-first那道红，加文档门禁的两遍红——三处**过宽**的断言',
    b: '、4行保留的失败原件（test-first那道红，加文档门禁的三遍红——四处**过宽**的断言' },
  { f: PROG, a: '红原件留在`h07g7b-doc-anchors-red-fixed-line-window.txt`；那一遍里其余五条红（四份活文档还没同步＋本报告当时还不存在）是门禁说对了话，改的是文档）',
    b: '红原件留在`h07g7b-doc-anchors-red-fixed-line-window.txt`' + FOURTH + '`h07g7b-doc-anchors-red-quoted-refutation.txt`。第一遍里其余五条红（四份活文档还没同步＋本轮阶段报告当时还不存在）是门禁说对了话，改的是文档不是门禁）' },
  { f: PROG, a: '台账由此是**24行＝21行带日志的命令（16 pass/fail全部`exit=0`＋2快照＋3保留失败）＋3行按已落盘记录求值的断言**，21份日志的采集时刻实测`08:40:59→09:03:12`（Asia/Hong_Kong，每一行按自己的落盘时刻登记而不是并成一个窗口）。',
    b: '台账由此是**25行＝22行带日志的命令（16 pass/fail全部`exit=0`＋2快照＋4保留失败）＋3行按已落盘记录求值的断言**，那22份日志的落盘时刻由台账逐行登记（起点实测08:40:59，最后落盘的是文档门禁自己那份绿日志），本段不把窗口并成一个数。' },

  // ---- HANDOFF
  { f: HAND, a: '、3行保留的失败原件（test-first那道红，加文档门禁的两遍红——三处**过宽**的断言',
    b: '、4行保留的失败原件（test-first那道红，加文档门禁的三遍红——四处**过宽**的断言' },
  { f: HAND, a: '红原件留在`h07g7b-doc-anchors-red-fixed-line-window.txt`）；台账由此是',
    b: '红原件留在`h07g7b-doc-anchors-red-fixed-line-window.txt`' + FOURTH + '`h07g7b-doc-anchors-red-quoted-refutation.txt`）；台账由此是' },
  { f: HAND, a: '**24行＝21行带日志的命令（16 pass/fail全部`exit=0`＋2快照＋3保留失败）＋3行按已落盘记录求值的断言**，21份日志的采集时刻实测`08:40:59→09:03:12`（Asia/Hong_Kong，每一行按自己的落盘时刻登记），盘上没有更早起始时刻的产物所以本段不宣称更早的窗口。',
    b: '**25行＝22行带日志的命令（16 pass/fail全部`exit=0`＋2快照＋4保留失败）＋3行按已落盘记录求值的断言**，那22份日志的落盘时刻由台账逐行登记（起点实测08:40:59，最后落盘的是文档门禁自己那份绿日志），盘上没有更早起始时刻的产物所以本段不宣称更早的窗口。' },

  // ---- history report: arithmetic
  { f: REP, a: '）、3 行保留的失败原件（test-first 那道红，加文档门禁的两遍红，见下一段）；台账由此是 **24 行＝21 行带日志的命令（16＋2＋3）＋3 行按已落盘记录求值的断言**，那 21 份日志的采集时刻实测 `08:40:59 → 09:03:12`（Asia/Hong_Kong），每一行按自己的落盘时刻登记而不是并成一个窗口。',
    b: '）、3 行保留的失败原件（test-first 那道红，加文档门禁的三遍红，见下一段）；台账由此是 **25 行＝22 行带日志的命令（16＋2＋4）＋3 行按已落盘记录求值的断言**，那 22 份日志的落盘时刻由台账逐行登记（起点实测 `08:40:59`，最后落盘的是文档门禁自己那份绿日志），本段不把窗口并成一个数。' },
  // ---- history report: the paragraph itself
  { f: REP, a: '保留下来的两份文档门禁红是检查自己的毛病，三处都是**过宽**而不是放松，其中两处就在盘上这两份红里。',
    b: '保留下来的三份文档门禁红是检查自己的毛病，四处都是**过宽**而不是放松，其中三处就在盘上这三份红里。' },
  { f: REP, a: '于是改成在两份「## 当前实施会话」标题之间取窗口。中间还有一处过宽',
    b: '于是改成在两份「## 当前实施会话」标题之间取窗口。第三遍（`h07g7b-doc-anchors-red-quoted-refutation.txt`，49 条里 1 条红）抓到第四处，它是第三处的镜像：窗口收紧之后，接力段自己引用那句被推翻的话来记录这次纠正，仍然被「这类字样一律不许出现」打死，于是改成按出现处判定——每一处提及必须在同一处文字里被推翻标记覆盖，裸一句「常量是 43」照样打红。这条规则不是为了让门禁变宽：绿的那一遍带着实测计数（mentions=1／unrefuted=0），而一个永远不会红的断言不值得写进门禁。中间还有一处过宽' },
  { f: REP, a: '这一条按事实登记为一次没能留住的证据。三处改的都是脚本，没有任何一条断言被放松。',
    b: '这一条按事实登记为一次没能留住的证据。四处改的都是脚本，没有任何一条断言被放松。' },

  // ---- playbook
  { f: PLAY, a: '、3 行保留的失败原件——test-first 那道红与文档门禁自己的两遍红）＋3 行按已落盘记录求值的断言**，那 21 份日志的采集时刻实测 08:40:59→09:03:12（Asia/Hong_Kong，每一行按自己的落盘时刻登记，而不是并成一个窗口）；',
    b: '、4 行保留的失败原件——test-first 那道红与文档门禁自己的三遍红，四处过宽的断言全部改的是检查本身而不是放松它）＋3 行按已落盘记录求值的断言**，那 22 份日志的落盘时刻由台账逐行登记（起点实测 08:40:59，最后落盘的是文档门禁自己那份绿日志，本段不把窗口并成一个数）；' },
];

let failed = 0;
for (const [i, e] of edits.entries()) {
  const t = fs.readFileSync(e.f, 'utf8');
  const a = t.indexOf(e.a);
  if (a < 0) { console.log(`FAIL #${i} anchor absent in ${e.f}`); failed++; continue; }
  if (t.indexOf(e.a, a + 1) >= 0) { console.log(`FAIL #${i} anchor hits more than once in ${e.f}`); failed++; continue; }
  fs.writeFileSync(e.f, t.slice(0, a) + e.b + t.slice(a + e.a.length));
  console.log(`OK   #${i} ${e.f.split('/').pop()} :: ${JSON.stringify(e.a.slice(0, 46))} -> ${e.b.length} chars`);
}
console.log(failed === 0 ? `all ${edits.length} edits landed` : `${failed} of ${edits.length} failed`);
process.exit(failed === 0 ? 0 : 1);

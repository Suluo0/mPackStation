// One-off: bring the three live documents and this round's ledger row in line with the ledger that is
// now actually on disk (24 rows = 16 pass/fail gates + 2 snapshots + 3 kept failures + 3 derived
// assertions, capture window measured from the logs). Each replacement must hit exactly once.
import fs from 'node:fs';

const edits = [];
function sub(file, anchorStart, anchorEnd, replacement, label) {
  edits.push({ file, anchorStart, anchorEnd, replacement, label });
}

const PROG = 'docs/active/issues/backend-project-filesystem-progress.md';
const HAND = 'docs/active/project-state/HANDOFF.md';
const REP = 'docs/active/project-state/history/2026-10-11-h07-delete-entry-tombstone-session-summary.md';
const PLAY = 'docs/active/architecture/resourcefs-agent-playbook.md';

// ---------------------------------------------------------------- progress record
sub(PROG,
  '、2行快照（工作树、迁移连续性）、2行保留的失败原件（上述test-first红',
  '＋3行按已落盘记录求值的断言**。',
  '、2行快照（工作树、迁移连续性：44个文件、无缺号、常量44、本轮新增1条）、3行保留的失败原件（test-first那道红，加文档门禁的两遍红——三处**过宽**的断言，改的都是检查本身而不是放松它：一，把「生产Go里出现`project_file_gone`字样」当违规来数，实测命中的全是引用契约的注释（生产Go 1处：`project_file_delete.go:158`；连本测试文件头共2处），于是改成禁止**被引号包住的Go字面量**，「状态码还没有发射点」这个要求一个字没变，这条红留在`h07g7b-doc-anchors-red-docs-not-synced.txt`；二，把「文档别把43说成当前值」做成整文档扫数字，那会报出合法的历史句子（契约05:47那段记录「0043把常量推到43」是它那一轮的真话），于是改成按文档点名引用本轮的migration＋只对**生活接力段**开窗，抓到它的那一遍日志被后一遍覆盖、盘上只剩改后的形状，按事实登记为一次没能留住的证据；三，生活接力段的窗口从文件头数30行，因而把上一段那句当时为真的「仍是43」也算了进来，于是改成在两份「## 当前实施会话」标题之间取，红原件留在`h07g7b-doc-anchors-red-fixed-line-window.txt`；那一遍里其余五条红（四份活文档还没同步＋本报告当时还不存在）是门禁说对了话，改的是文档）；台账由此是**24行＝21行带日志的命令（16 pass/fail全部`exit=0`＋2快照＋3保留失败）＋3行按已落盘记录求值的断言**，21份日志的采集时刻实测`08:40:59→09:03:12`（Asia/Hong_Kong，每一行按自己的落盘时刻登记而不是并成一个窗口）。',
  'progress: ledger arithmetic + three over-broad assertions');

// ---------------------------------------------------------------- HANDOFF
sub(HAND,
  '、2行快照（工作树、迁移连续性）、2行保留的失败原件（test-first那道红',
  '＋3行按已落盘记录求值的断言**。',
  '、2行快照（工作树、迁移连续性：44个文件、无缺号、常量44、本轮新增1条）、3行保留的失败原件（test-first那道红，加文档门禁的两遍红——三处**过宽**的断言，改的都是检查本身：一，把「生产Go里出现`project_file_gone`字样」当违规来数、实测命中的全是引用契约的注释（生产Go 1处：`project_file_delete.go:158`；连本测试文件头共2处），于是改成禁止被引号包住的Go字面量，「状态码还没有发射点」这个要求一个字没变，这条红留在`h07g7b-doc-anchors-red-docs-not-synced.txt`，那一遍里其余五条红（四份活文档还没同步＋本轮阶段报告当时还不存在）是门禁说对了话、改的是文档；二，把「文档别把43说成当前值」做成整文档扫数字会报出合法的历史句子，于是改成按文档点名引用本轮的migration＋只对**生活接力段**开窗，抓到它的那一遍日志被后一遍覆盖、盘上只剩改后的形状；三，接力段窗口从文件头数30行，因而继承了上一段那句当时为真的「仍是43」，于是改成在两份「## 当前实施会话」标题之间取，红原件留在`h07g7b-doc-anchors-red-fixed-line-window.txt`）；台账由此是**24行＝21行带日志的命令（16 pass/fail全部`exit=0`＋2快照＋3保留失败）＋3行按已落盘记录求值的断言**，21份日志的采集时刻实测`08:40:59→09:03:12`（Asia/Hong_Kong，每一行按自己的落盘时刻登记），盘上没有更早起始时刻的产物所以本段不宣称更早的窗口。',
  'HANDOFF: ledger arithmetic + three over-broad assertions');

// ---------------------------------------------------------------- history report, two places
sub(REP,
  '、2 行快照（工作树、迁移连续性：44 个文件、无缺号、常量 44、本轮新增 1 条）、2 行保留的失败原件；台账由此是 **23 行＝20 行命令（16＋2＋2）＋3 行按已落盘记录求值的断言**。',
  null,
  '、2 行快照（工作树、迁移连续性：44 个文件、无缺号、常量 44、本轮新增 1 条）、3 行保留的失败原件（test-first 那道红，加文档门禁的两遍红，见下一段）；台账由此是 **24 行＝21 行带日志的命令（16＋2＋3）＋3 行按已落盘记录求值的断言**，那 21 份日志的采集时刻实测 `08:40:59 → 09:03:12`（Asia/Hong_Kong），每一行按自己的落盘时刻登记而不是并成一个窗口。',
  'report: ledger arithmetic');

sub(REP,
  '保留下来的第二份失败是新写的文档门禁第一遍的自己毛病，两处都是**过宽**',
  '两处都改脚本、不放松断言。',
  '保留下来的两份文档门禁红是检查自己的毛病，三处都是**过宽**而不是放松，其中两处就在盘上这两份红里。第一遍（`h07g7b-doc-anchors-red-docs-not-synced.txt`，47 条断言里 6 条红）里的过宽那一条是：它把「生产 Go 里出现 `project_file_gone` 字样」当成违规来数，实测命中的全是引用契约的注释（生产 Go 1 处：`project_file_delete.go:158`；连本测试文件头共 2 处），于是断言改成禁止**被引号包住的 Go 字面量**——「状态码还没有任何发射点」这个要求一个字没变，度量变准了；同一遍里其余五条红（四份活文档还没同步、本报告当时还不存在）是门禁说对了话，改的是文档而不是门禁。第二遍（`h07g7b-doc-anchors-red-fixed-line-window.txt`，49 条里 1 条红）抓到第三处：生活接力段的窗口从文件头数 30 行，因而把上一段那句当时为真的「仍是 43」也算了进来，于是改成在两份「## 当前实施会话」标题之间取窗口。中间还有一处过宽是「不许把 43 说成当前值」那条曾经按整文档扫数字，那会报出合法的历史句子（契约 05:47 那段记录「0043 把常量推到 43」正是它那一轮的真话），于是改成按文档点名引用本轮的 migration、只对**生活接力段**开窗、冻结的分轮历史报告豁免——抓到它的那一遍日志被后一遍覆盖，盘上只剩它改后的形状，这一条按事实登记为一次没能留住的证据。三处改的都是脚本，没有任何一条断言被放松。',
  'report: three over-broad assertions');

// ---------------------------------------------------------------- playbook: give it the ledger sentence
sub(PLAY,
  '这三道是全量纪律。',
  null,
  '这三道是全量纪律。台账 `h07g7b-gates-summary.txt`／`.json` 共 **24 行＝21 行带日志的命令（16 道 pass/fail 全部 `exit=0`、2 行快照、3 行保留的失败原件——test-first 那道红与文档门禁自己的两遍红）＋3 行按已落盘记录求值的断言**，那 21 份日志的采集时刻实测 08:40:59→09:03:12（Asia/Hong_Kong，每一行按自己的落盘时刻登记，而不是并成一个窗口）；源码指纹后端 **2391**／前端 **233** 个文件：相对上一段 `h07g7a`（2389）新增 2（0044 与它的测试）＋改动 3（`store.go`/`project_file_delete.go`/`project_file_identity.go`）＝恰好本轮声明的 5 个文件，相对长程基线 `h02d-icon-bytes`（2367）新增 24＋改动 9、其余 2358 逐字节未变，解释不了的 28 条逐条按各轮自己的 `this_round_files` 归属、归属不了 0 条，前端相对两份基线的改动／新增／移除全为 0。',
  'playbook: ledger + fingerprint sentence');

let failed = 0;
for (const e of edits) {
  const t = fs.readFileSync(e.file, 'utf8');
  const a = t.indexOf(e.anchorStart);
  if (a < 0 || t.indexOf(e.anchorStart, a + 1) >= 0) {
    console.log(`FAIL [${e.label}] start anchor hits ${a < 0 ? 0 : 'more than once'}`);
    failed++; continue;
  }
  let end = a + e.anchorStart.length;
  if (e.anchorEnd) {
    const b = t.indexOf(e.anchorEnd, end);
    if (b < 0) { console.log(`FAIL [${e.label}] end anchor not found after start`); failed++; continue; }
    end = b + e.anchorEnd.length;
  }
  const old = t.slice(a, end);
  const next = t.slice(0, a) + e.replacement + t.slice(end);
  if (next.indexOf(e.replacement) < 0) { console.log(`FAIL [${e.label}] replacement absent after write`); failed++; continue; }
  fs.writeFileSync(e.file, next);
  console.log(`OK   [${e.label}] replaced ${old.length} chars -> ${e.replacement.length} chars`);
  console.log(`     old: ${JSON.stringify(old.slice(0, 90))}…${JSON.stringify(old.slice(-60))}`);
}
console.log(failed === 0 ? `all ${edits.length} edits landed` : `${failed} of ${edits.length} edits failed`);
process.exit(failed === 0 ? 0 : 1);

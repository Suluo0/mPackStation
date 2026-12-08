// H07 slice six close: refresh docs/active/project-state/state.json, re-run the fingerprint recorder so its
// record hashes the final script set, then write the post-checkpoint verification that re-measures every
// claim the round made.
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07f-storage-close.mjs
// Read-only against the code tree: it runs no build and no test, never opens the shared database, never
// stages. The only files it writes are state.json, the two fingerprint records (via the recorder), its own
// console log, and its own verification record.
import { execFileSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
// five levels up: resourcefs-2026-10-11 -> evidence -> tests -> active -> docs -> repository root
const root = path.resolve(here, '../../../../..');
const ev = 'docs/active/tests/evidence/resourcefs-2026-10-11';
const evAbs = path.join(root, ev);
const stateRel = 'docs/active/project-state/state.json';
if (!fs.existsSync(path.join(root, stateRel)) || !fs.existsSync(path.join(root, ev))) {
  console.error('derived repository root is wrong: ' + root);
  process.exit(1);
}
const sha = (bytes) => crypto.createHash('sha256').update(bytes).digest('hex').toUpperCase();
// The working tree fingerprint stored in state.json is lowercase, unlike every other hash in this rounds
// evidence; the assert below is what caught the difference, so the writer has to match the stored form.
const worktreeFingerprint = (list) => 'sha256:' + crypto.createHash('sha256').update(Buffer.from(list.join('\n'), 'utf8')).digest('hex');
const readText = (abs) => fs.readFileSync(abs, 'utf8');
const loadJson = (abs) => JSON.parse(readText(abs));
const absOf = (rel) => path.join(root, rel);
const errors = [];
const assert = (name, ok, detail) => { if (!ok) errors.push(name + ' -> ' + detail); return ok; };

const ledger = loadJson(absOf(path.join(ev, 'h07f-storage-gates-summary.json')));
const stamp = ledger.stamp;
const localIso = stamp.replace(' ', 'T') + '+08:00';
const commandRows = ledger.gates.filter((r) => r.exit !== undefined && r.detail === undefined);
const assertionRows = ledger.gates.filter((r) => r.detail !== undefined);

// ---------- 1. state.json, pass one: checkpoint, task, structure, next_session ----------
const rawBefore = readText(absOf(stateRel));
const parsed = JSON.parse(rawBefore);
assert('state-json-format-round-trip', JSON.stringify(parsed, null, 2).replace(/\n/g, '\r\n') + '\r\n' === rawBefore, 'reformatting state.json with no change is not byte-identical, so writing it back would move lines nobody edited');
if (errors.length) { console.error(errors.join('\n')); process.exit(1); }

const taskIndex = parsed.tasks.findIndex((t) => t.id === 'task-9e6b402b');
assert('task-lookup', taskIndex >= 0, 'no task with id task-9e6b402b in state.json; refusing to write a checkpoint against a task that is not there');
const task = parsed.tasks[taskIndex];
const priorPorcelain = parsed.repository.status_porcelain.slice();
const priorFingerprint = parsed.repository.working_tree_fingerprint;
// The fingerprint is reproducible from the list the state file already carries; checking that here means
// the value written below is the same function of the same data, not a number copied from a different tool.
assert('prior-fingerprint-reproducible', worktreeFingerprint(priorPorcelain) === priorFingerprint, 'sha256(join of the stored porcelain list) does not equal the stored working_tree_fingerprint');

const porcelainCountAtBattery = Number(ledger.gates.find((r) => r.gate === 'worktree-assert').detail.match(/porcelain (\d+)/)[1]);

const checkpointNote = [
  'H07第六段落地的是契约的前置存储而不是端点：`docs/active/api/project-files.md`「实现本契约所需的改动」第1、2、4条变成了schema与代码，第5—7条一条没动。',
  '新增`apps/server/internal/store/migrations/0043_project_file_directory_identity.sql`（55行，`CurrentSchemaVersion` 42→43）：`project_file_directories`八列（`id`带1—128长度CHECK、可空`origin_key`与64位小写`payload_sha256`作目录创建的重放凭证、主键`(pack_id,root_id,id)`、`UNIQUE(pack_id,root_id,path_key)`、外键指向`project_roots`并`ON DELETE CASCADE`，`:7-21`）；路径互斥写成双向四个触发器（`:26-37`，目录与文件各有插入与改路径两条，`UPDATE OF path,path_key`必须纳入因为移动就是一次路径变更，只挡INSERT等于给移动留了一条绕过同一条规则的缝）；目录身份不可变只冻`id`/`root_id`/`pack_id`而`path`/`path_key`可改（`:40-41`，这是「ID稳定、路径可变」的存储表达）；`BEFORE DELETE`在`status=\'prepared\'`意图在场时不许删对应目录行（`:44-46`）。`project_file_entries`新增可空`entry_id`＋部分唯一索引＋不可变触发器（`:48-49`、`:53-55`）。',
  '两处有意偏离契约措辞，都先写回契约再落地：`0035:63`那条参照触发器是无条件的，实现加了`WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id`，因为SQLite在迁移里算不出sha256、既有行只能带`NULL`升级，照抄会让未来那次「把`NULL`填成正式ID」的登记扫描被这条约束自己拒绝；表级`UNIQUE(pack_id,root_id,entry_id)`改成可空列＋`WHERE entry_id IS NOT NULL`的部分唯一索引，因为`ALTER TABLE ADD COLUMN`加不了表级唯一约束（`0015:14`是同一先例）。对外语义一个字没变：铸过的ID永不改写。',
  '模块`DirectoryPage.Total`（`modules/resourcefs/directory.go:30-35`、赋值`:166`）取同一次扫描的整层长度，因此分页窗口与整层数量不可能对「这一层有多少条」给出两个答案，被隐藏的`.resourcefs-…deleted`暂存名在两者里都不是条目；「有界的是响应而不是扫描」这句限制原样对外。store新增`CountPendingProjectFileChanges`（`apps/server/internal/store/project_file_journal.go:382-391`，只数`status=\'pending\'`、按包作用域、无游标、空packID按既有约定回`ErrInvalidArgument`）。给它写测试时测出必须写下来的事实：生产代码里没有任何一处把`project_file_changes.status`写成`indexed`（`\'indexed\'`在非测试Go里出现0次），改判`superseded`只有`project_file_delete.go:139`与`project_file_parse.go:184`两处，而`project_file_parse.go:133`会把`parse_run_id`挂在一条仍为`pending`的行上——所以`pending`的准确含义是「这条变更还没被同路径的更新版本取代」，不是「还没被解析」，契约、代码注释与测试头部都按这个含义重写而没有夸大。夹具另教两条：`RegisterProjectRoot`（`project_file_journal.go:38`）拒绝任何不等于该包已绑定`instance_dir`的目录且`project_roots`带`UNIQUE(pack_id,directory)`，「一个包多个可写根」今天在store API上写不出来，测试里的第二个根只能直接`INSERT INTO project_roots`；`mode`有`CHECK(mode BETWEEN 0 AND 511)`，POSIX权限要按420（0o644）存。测试先行的红可复现：`no such table: project_file_directories`与`first.Total undefined`。',
  '验收：33道门禁全部exit=0（窗口' + ledger.window + '，Asia/Hong_Kong，单次顺序执行、汇总最后一次性落盘），台账构成按事实是13行各自带日志的执行命令＋20行电池内按已落盘数据与树本身求值的断言（断言行没有自己的日志，它的`detail`就是实测值）。定向为store 12项PASS／0FAIL／0SKIP（`project_file_directory_identity_test.go`的11条，含把`CurrentSchemaVersion`与`MAX(version)`/`COUNT(*)`一起对上43、以及42→43升级后既有行逐字节不变且目录表必须为空的保行测试；加`TestCountPendingProjectFileChangesCountsOnePacksPendingRows`）与模块`TestListDirectory*`6项；全量为后端`go test -count=1 -p 1 ./...`13个包ok、`go build`/`go vet`、独立模块`GOWORK=off go test -count=1 -p 1 ./...`＋vet、固定原生匹配器测试/vet、`go mod verify`（all modules verified）、本轮6个Go文件`gofmt`（日志为空）、前端130/130与生产构建；形状与说法类门禁是迁移连续性（43个文件、无缺号、常量43）、0043的17条原文断言、契约与playbook与`contract.md`的「说的必须是现在的真话」门禁（stale 0／missing 0）、`docs/active`相对链接；纪律门禁给出staged 0、porcelain `-uall` ' + porcelainCountAtBattery + '行、HEAD`e683b07`与分支`DEV_2610-WK2`未变，以及共享开发库只被`stat`（`%TEMP%\\mpack-data\\mpackstation.db`，size 9453961216、mtime 2026-10-08T11:08:05.468Z、WAL 486460792／2026-10-08T18:15:09.794Z，没有打开、没有迁移、没有写）。电池自己的两处缺陷当场照实处理：`gofmt`那道把仓库相对路径拼进了`cd apps/server`之后的子目录，第一次报回11条`GetFileAttributesEx … cannot find the path`而不是任何真实格式问题，失败原件保留为`h07f-storage-gofmt-broken-first-attempt.txt`、修脚本之后整份电池重跑（同一次自审里`go mod verify`与web3通过数两条断言补实、`encoding`那处无意义三元式改掉、共享库文件名从`mpack.db`纠正为`mpackstation.db`）；「未编辑任何已应用迁移」在共享脏树里不能靠git读出来（0035—0042本就是未跟踪状态，`git status`对它们永远只有`??`），改为这八份文件的mtime必须都早于0043的写入时刻、且逐文件SHA-256记进账本供后续比对。',
  '源码指纹后端2387个文件：相对上一段`h07e-contract`（2384）改动4（`store.go`/`project_file_journal.go`/`directory.go`/`directory_test.go`）＋新增3（0043与两份新store测试）＋移除0＝恰好本轮声明的7个文件，`this_round_files_not_in_prior_delta`与`added_since_prior_round_by_others`皆空；相对长程基线`h02d-icon-bytes`（2367）改动9＋新增20、其余2358逐字节未变，其中属本轮的是2改动＋5新增（`directory.go`与`directory_test.go`相对该基线仍是新增），其余7改动＋15新增逐一回落进H07第一至四段自己声明的`this_round_files`，因此`changed_by_others`与`added_by_others`皆空、`others_untouched`为真；两套基线的字段口径写在记录的`field_semantics`里。前端233个文件相对两份基线的改动／新增／移除全为0。本轮证据落在按日期新建的`docs/active/tests/evidence/resourcefs-2026-10-11/`（前五段在`resourcefs-2026-10-10/`）。`directory.go`因新增注释与字段整体下移6行，本轮把契约与playbook里全部`directory.go:`引用按原文重新对齐，并声明第五段那份把旧行号钉成字面量的文档门禁`h07e-contract-contract-facts.mjs`作废——这是「文档门禁钉原文」这一设计的代价：它防住漂移，也要求在合法改动时由改动的那一轮把话说清楚。',
  '未验收与保留：`project_file_directories`今天是一张空表、既有`project_file_entries`行的`entry_id`全是`NULL`，表与列已经在但还没被填，所以既有文件与既有目录仍然没有可用ID（新建的文件会在创建路径上拿到ID），登记扫描因此是契约覆盖真实包的必经下一步，而契约不接受「改成按路径写」这种把路径塞进路由的绕法；第5—7条（service八个方法、`routes_project_files.go`＋十六进制版`parseIfMatch`、web3的zod与契约测试）未动，137条已注册路由里指向项目文件的仍为0条；`-race`本机不可用（cgo需gcc），本轮不声称竞态证据；共享运行库本轮未打开、0040／0041／0042／0043都没有在那里应用，本轮未起停`scripts/dev.ps1`/`dev-stop.ps1`、未触碰`%TEMP%\\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这一段由存储回归与文档门禁证明而不是由任何运行时行为证明；凡依赖跨平台语义的条款（大小写折叠、`CON`一类保留名、链接位置）此刻只有Windows/NTFS的实测背景，Linux/macOS仍标待验收。H07第六段不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01、H02四段、H03与H07前五段各自验收仍pending，H04需用户当轮明示才开工。无提交或推送、未编辑任何已应用迁移、未新增依赖、未reset/clean或广泛stage他人既有改动，`pack-44a01868d84cd1248352802b`与原导入备份保留。',
].join('');

parsed.checkpoint = {
  id: 'cp-2026-10-11-h07-directory-identity-storage',
  context_completeness: 'partial',
  created_at: parsed.checkpoint.created_at,
  note: checkpointNote,
  updated_at: localIso,
};

const patchOnce = (label, text, from, to) => {
  const hits = text.split(from).length - 1;
  assert(label, hits === 1, 'patch matched ' + hits + ' times, expected exactly 1: ' + from.slice(0, 48));
  return hits === 1 ? text.replace(from, to) : text;
};

const sliceSixClause = '、H07第六段（把契约前置第1、2、4条落成schema与代码：`0043_project_file_directory_identity.sql`（版本42→43）新建`project_file_directories`（`id`带1—128长度CHECK、`path`/`path_key`、可空`origin_key`＋64位小写`payload_sha256`作目录创建的重放凭证，主键`(pack_id,root_id,id)`、`UNIQUE(pack_id,root_id,path_key)`、外键到`project_roots`并CASCADE）＋双向路径互斥的四个触发器＋目录身份不可变而`path`可改＋未决意图在场时不许删目录行，并给`project_file_entries`加可空`entry_id`＋部分唯一索引＋不可变触发器；两处有意偏离契约措辞（`WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id`相对`0035:63`的无条件形态、部分唯一索引相对表级`UNIQUE`且`0015:14`为先例）已先写回契约再落地；`DirectoryPage.Total`取同一次扫描的整层长度，store`CountPendingProjectFileChanges`（`project_file_journal.go:382-391`）只数`status=\'pending\'`；测出的存储事实包括生产代码从不写`indexed`（因此`pending`的准确含义是「还没被同路径的更新版本取代」而不是「还没被解析」）、`RegisterProjectRoot`拒绝任何非该包已绑定`instance_dir`的目录、`mode`的0—511 CHECK要求POSIX权限按420存；八个端点仍然不存在、137条已注册路由里指向项目文件的0条、第5—7条前置改动未动、`project_file_directories`是空表且既有`entry_id`全为`NULL`）';
task.summary = patchOnce('task-summary-anchor-1', task.summary, '`CurrentSchemaVersion`仍42）。均只有Windows证据', '`CurrentSchemaVersion`在第五段当时仍42）。' + sliceSixClause + '。均只有Windows证据');
task.summary = patchOnce('task-summary-anchor-2', task.summary, '（契约已定名，依赖顺序是新migration（目录表＋`entry_id`与不可变触发器）→模块`DirectoryPage`带出整层计数→store的pending计数→service八个方法', '（契约已定名，前置第1、2、4条已由H07第六段落地为migration 0043的`project_file_directories`与可空`entry_id`及其不可变触发器、`DirectoryPage.Total`、`CountPendingProjectFileChanges`，剩下的顺序是service八个方法');
task.updated_at = localIso;

const backendClaim = 'H07第六段（契约前置存储：migration 0043、`DirectoryPage.Total`、`CountPendingProjectFileChanges`）的后端门禁：33道全部exit=0，逐道退出码与`detail`记在`h07f-storage-gates-summary.txt`／`.json`（窗口' + ledger.window + '，单次顺序执行、汇总最后一次性落盘）。台账33行的构成按事实说清：13行是各自带日志的执行命令，20行是电池内按已落盘数据与树本身求值的断言，断言行没有自己的日志、它的`detail`就是实测值。定向证据是store 12项PASS／0FAIL／0SKIP（0043的11条升级与约束测试含`CurrentSchemaVersion`与`MAX(version)`/`COUNT(*)`双断言、以及42→43后既有行逐字节不变且目录表必须为空的保行测试，加pending计数1条）与模块`TestListDirectory*`6项；全量回归是后端无缓存`go test -count=1 -p 1 ./...`（13个包ok）、`go build`/`go vet`、独立模块`GOWORK=off go test -count=1 -p 1 ./...`与vet、固定原生匹配器测试/vet、`go mod verify`（all modules verified）、本轮6个Go文件的`gofmt`（日志为空即零未格式化）、前端130/130与生产构建。形状与说法门禁是迁移连续性（43个文件、无缺号、常量43）、0043形状17条原文断言、契约与playbook与`contract.md`的「说的必须是现在的真话」门禁（stale 0／missing 0）与`docs/active`相对链接。纪律门禁给出staged 0、porcelain `-uall` ' + porcelainCountAtBattery + '行、HEAD`e683b07`与分支`DEV_2610-WK2`未变，以及共享开发库`%TEMP%\\mpack-data\\mpackstation.db`只被`stat`（size 9453961216、mtime 2026-10-08T11:08:05.468Z、WAL 486460792／2026-10-08T18:15:09.794Z，没有打开、没有迁移、没有写）。测试先行的红可复现：`no such table: project_file_directories`与`first.Total undefined`。本轮测出的存储事实决定了两处措辞：生产代码从不把`project_file_changes.status`写成`indexed`（`\'indexed\'`在非测试Go里0次）、`superseded`只在`project_file_delete.go:139`与`project_file_parse.go:184`写入、而`project_file_parse.go:133`会把`parse_run_id`挂在仍为`pending`的行上，所以`pending`说的是「还没被同路径的更新版本取代」而不是「还没被解析」，契约里`total`的口径、代码注释与测试头部都按这个含义重写而没有夸大；`RegisterProjectRoot`（`project_file_journal.go:38`）拒绝任何不等于该包已绑定`instance_dir`的目录且`project_roots`带`UNIQUE(pack_id,directory)`，因此「一个包多个可写根」今天在store API上写不出来；`mode`有`CHECK(mode BETWEEN 0 AND 511)`所以POSIX权限按420存。两处门禁自身的毛病照实留着：`gofmt`那道把仓库相对路径拼进了`cd apps/server`之后的子目录，第一次报回11条`GetFileAttributesEx … cannot find the path`而不是任何真实格式问题，失败原件保留为`h07f-storage-gofmt-broken-first-attempt.txt`、修的是脚本不是断言、整份电池随后重跑；「未编辑任何已应用迁移」在共享脏树里不能靠git读出来（0035—0042本就未跟踪，`git status`对它们永远只有`??`），改为这八份文件的mtime都早于0043的写入时刻且逐文件SHA-256记进账本。源码指纹后端2387个文件：相对上一段`h07e-contract`（2384）改动4＋新增3＋移除0＝恰好本轮声明的7个文件（`store.go`/`project_file_journal.go`/`directory.go`/`directory_test.go`改动，0043与两份新store测试新增），`this_round_files_not_in_prior_delta`与`added_since_prior_round_by_others`皆空；相对长程基线`h02d-icon-bytes`（2367）改动9＋新增20、其余2358逐字节未变，属本轮的是2改动＋5新增，其余7改动＋15新增逐一回落进H07第一至四段自己声明的`this_round_files`，因此`changed_by_others`与`added_by_others`皆空。本轮无新增依赖、除0043外无schema动作（`CurrentSchemaVersion` 42→43）、无新HTTP端点、无service方法、无调用者、未编辑任何已应用迁移、无`-race`证据（本机cgo需gcc而未装）、共享运行库未被触碰且0040/0041/0042/0043都没有在那里应用，因此这一段由存储回归与文档门禁证明，而不是由任何运行时行为证明。';
const frontendClaim = 'H07第六段的前端门禁：本轮前端为有意空范围（这一段只做schema与两个计数端口，契约第7条前置改动要求web3的zod schema、夹具与一条`*-contract.test.mjs`契约测试在service与httpapi之后才写）。两道门禁exit=0：`apps/web3`26个测试文件130项通过、0失败（`node --test`的报告按`pass N`／`fail N`解析并断言`webPass >= 130 && webFail === 0`；脚本初版用`/^# pass /`匹配Node实际输出的`ℹ pass 130`格式因而打印出空值，已按实测改正而不是放松断言），生产构建`tsc -b && vite build`退出0且含类型检查。源码指纹233个文件相对长程基线与上一段`h07e-contract`快照的改动／新增／移除全为0，即模块层已带出`Total`、主机侧已落地0043之后，未改动的apps/web3仍全部通过、夹具仍逐字段比对live响应、构建仍成功。契约要求的`src/api/projectFiles.ts`今天不存在，前端因此没有任何新增调用者；未重启共享服务，无页面级或浏览器级证据。';
for (const entry of [{ type: 'validation', level: 'observed', claim: backendClaim, source: ev + '/h07f-storage-backend-verification.json' }, { type: 'validation', level: 'observed', claim: frontendClaim, source: ev + '/h07f-storage-frontend-verification.json' }]) {
  if (!task.evidence.some((e) => e.source === entry.source && String(e.claim).slice(0, 20) === entry.claim.slice(0, 20))) task.evidence.push(entry);
}

const codeFiles = ['apps/server/internal/store/store.go', 'apps/server/internal/store/project_file_journal.go', 'apps/server/internal/store/project_file_directory_identity_test.go', 'apps/server/internal/store/project_file_changes_pending_count_test.go', 'apps/server/internal/store/migrations/0043_project_file_directory_identity.sql', 'modules/resourcefs/directory.go', 'modules/resourcefs/directory_test.go'];
const docFiles = ['docs/active/api/project-files.md', 'docs/active/api/contract.md', 'docs/active/architecture/resourcefs-agent-playbook.md', 'docs/active/issues/backend-project-filesystem-progress.md', 'docs/active/project-state/HANDOFF.md', 'docs/active/project-state/history/2026-10-11-h07-directory-identity-storage-session-summary.md', stateRel];
const evidenceFilesAtOne = fs.readdirSync(evAbs).sort().map((f) => ev + '/' + f);
for (const rel of [...codeFiles, ...docFiles, ...evidenceFilesAtOne]) if (!task.related_files.includes(rel)) task.related_files.push(rel);

parsed.repository.structure = patchOnce('repository-structure-anchor', parsed.repository.structure, '当前代码 schema 42；共享运行服务上次观测 schema 33，迁移34至42未加载', '当前代码 schema 43（本轮新增migration 0043，实测0001—0043连续无缺号）；共享运行服务本轮未打开，其schema只在更早轮次观测过、两处文档留下33与39两个陈旧数字，0040至0043都未在那里应用');

parsed.next_session.first_action = patchOnce('first-action-anchor-1', parsed.next_session.first_action, '下一段是**实现这份契约**，且必须按它自己给的依赖顺序：①新migration——目录条目表', '下一段仍是**实现这份契约**。前置三项已由H07第六段落地（①migration 0043建`project_file_directories`与可空`entry_id`＋不可变触发器，其中两处有意偏离契约措辞并已在契约里登记：触发器加了`WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id`因为SQLite在迁移里算不出sha256、既有行只能带`NULL`升级；`entry_id`用可空列＋部分唯一索引因为`ALTER TABLE`加不了表级唯一约束；②`DirectoryPage.Total`取同一次扫描的整层长度；③store的`CountPendingProjectFileChanges`，其`pending`按实测含义是「还没被同路径的更新版本取代」，生产代码从不写`indexed`），因此剩下的顺序从④开始；①原设想的那条新migration的内容为——目录条目表');
parsed.next_session.first_action = patchOnce('first-action-anchor-2', parsed.next_session.first_action, '届时共享库才会从版本39升到42及以上', '届时共享库才会从它当前那个未在本轮观测的版本升到43');
parsed.next_session.first_action = patchOnce('first-action-anchor-3', parsed.next_session.first_action, '目标active，本轮交付H07第五段（FS-02的**正式HTTP契约**', '目标active，本轮交付H07第六段（契约前置存储：migration 0043、`DirectoryPage.Total`、`CountPendingProjectFileChanges`；无端点、无调用者，33道门禁exit=0）。上一段交付H07第五段（FS-02的**正式HTTP契约**');
parsed.next_session.read_first = [...new Set([...parsed.next_session.read_first, 'docs/active/tests/evidence/resourcefs-2026-10-11/h07f-storage-gates-summary.txt', 'docs/active/project-state/history/2026-10-11-h07-directory-identity-storage-session-summary.md'])];

const writeState = () => fs.writeFileSync(absOf(stateRel), JSON.stringify(parsed, null, 2).replace(/\n/g, '\r\n') + '\r\n', 'utf8');
// Everything that guards the content of state.json has now been evaluated: the format round-trip, the
// reproducibility of the prior fingerprint, the task lookup and every patchOnce anchor. A failure here
// must stop before the write, because a half-patched state file is worse than an unbooked round.
if (errors.length) { console.error('REFUSING TO WRITE state.json\n' + errors.join('\n')); process.exit(1); }
writeState();
console.log('state.json pass one written: checkpoint ' + parsed.checkpoint.id + ', task index ' + taskIndex);

// ---------- 2. re-run the fingerprint recorder so its record hashes the final script set ----------
const recorderOut = execFileSync('node', [absOf(path.join(ev, 'h07f-storage-source-fingerprint.mjs'))], { cwd: root, encoding: 'utf8' });
fs.writeFileSync(absOf(path.join(ev, 'h07f-storage-fingerprint-console.txt')), recorderOut, 'utf8');
const backend = loadJson(absOf(path.join(ev, 'h07f-storage-backend-verification.json')));
const frontend = loadJson(absOf(path.join(ev, 'h07f-storage-frontend-verification.json')));

// ---------- 3. close proof: recompute everything the round claimed ----------
const proofOf = (record, file) => {
  // Each record states its own selection rule, so the base comes from the record rather than from a
  // hard-coded guess: joining frontend keys onto the repository root once made a complete snapshot look
  // entirely missing.
  const base = /relative to apps\/web3/.test(record.selection_rule) ? path.join(root, 'apps/web3') : root;
  const keys = Object.keys(record.source_hashes);
  const mismatches = []; const missing = [];
  let rechecked = 0;
  for (const key of keys) {
    const abs = path.join(base, ...key.split('\\'));
    if (!fs.existsSync(abs)) { missing.push(key); continue; }
    if (sha(fs.readFileSync(abs)) !== record.source_hashes[key]) mismatches.push(key);
    rechecked++;
  }
  assert('hash-recheck-count-' + file, rechecked === keys.length, 'rechecked ' + rechecked + ' of ' + keys.length + ' declared hashes, missing ' + missing.length + ': ' + missing.slice(0, 3).join(', '));
  assert('hash-recheck-mismatch-' + file, mismatches.length === 0, 'files whose bytes no longer match the record: ' + mismatches.slice(0, 5).join(', '));
  return { record: file, keys_relative_to: base === root ? 'repository root' : 'apps/web3', selection_rule: record.selection_rule, source_count: keys.length, hashes_rechecked: rechecked, mismatches, missing, rechecked_equals_declared: rechecked === keys.length };
};
const proofs = [proofOf(backend, 'h07f-storage-backend-verification.json'), proofOf(frontend, 'h07f-storage-frontend-verification.json')];

// The gate ledger: every command row must have its log on disk, no log may be unclaimed, and the window
// the two records quote must be the window the battery wrote.
const summaryTxt = readText(absOf(path.join(ev, 'h07f-storage-gates-summary.txt')));
const logFiles = fs.readdirSync(evAbs).filter((f) => f.endsWith('.txt') && !f.endsWith('-console.txt')).sort();
const rows = summaryTxt.trim().split(/\r?\n/);
const doneRow = rows[rows.length - 1];
assert('ledger-done-row', doneRow.startsWith('DONE'), 'last row of the summary is not DONE: ' + doneRow);
assert('ledger-row-count', rows.length - 1 === ledger.gates.length, 'summary carries ' + (rows.length - 1) + ' gate rows but the json ledger declares ' + ledger.gates.length);
assert('ledger-all-zero', ledger.gates_failed === 0 && ledger.gates.every((r) => r.exit === 0), 'ledger reports ' + ledger.gates_failed + ' failed gates');
assert('ledger-shape', commandRows.length === 13 && assertionRows.length === 20 && backend.gates_command_rows === 13 && backend.gates_assertion_rows === 20, 'command rows ' + commandRows.length + ', assertion rows ' + assertionRows.length + ', record says ' + backend.gates_command_rows + '/' + backend.gates_assertion_rows);
assert('window-agrees', backend.gate_window === ledger.window && frontend.timestamp !== undefined && ledger.window === '2026-10-11 06:17:45 → 2026-10-11 06:20:53', 'window mismatch: record ' + backend.gate_window + ' vs ledger ' + ledger.window);
const expectedLogs = commandRows.map((r) => 'h07f-storage-' + r.gate + '.txt');
const orphanLogs = logFiles.filter((f) => !expectedLogs.includes(f) && f !== 'h07f-storage-gates-summary.txt' && f !== 'h07f-storage-gofmt-broken-first-attempt.txt');
const absentLogs = expectedLogs.filter((f) => !logFiles.includes(f));
assert('every-command-row-has-a-log', absentLogs.length === 0, 'command rows without a log file: ' + absentLogs.join(', '));
assert('no-unclaimed-logs', orphanLogs.length === 0, 'log files nobody ran: ' + orphanLogs.join(', '));

// Focused counts re-read from the logs rather than trusted from the ledger.
const countRuns = (file) => {
  const text = readText(absOf(path.join(ev, file)));
  const top = new Set();
  for (const m of text.matchAll(/^=== RUN\s+(\S+)$/gm)) if (!m[1].includes('/')) top.add(m[1]);
  return {
    top_level: top.size,
    pass_lines: (text.match(/^--- PASS/gm) || []).length,
    fail: (text.match(/^--- FAIL|^\s*FAIL/gm) || []).length,
    skip: (text.match(/^--- SKIP/gm) || []).length,
  };
};
const storeFocus = countRuns('h07f-storage-store-focus.txt');
const moduleFocus = countRuns('h07f-storage-module-focus.txt');
assert('store-focus-agrees', storeFocus.skip === 0 && storeFocus.fail === 0 && storeFocus.top_level === ledger.store_focused.pass, 'store focus measured top-level ' + storeFocus.top_level + ' vs ledger ' + ledger.store_focused.pass + ' (skip ' + storeFocus.skip + ', fail ' + storeFocus.fail + ', --- PASS lines ' + storeFocus.pass_lines + ')');
assert('module-focus-agrees', moduleFocus.fail === 0 && moduleFocus.skip === 0 && moduleFocus.top_level === ledger.module_focused.pass, 'module focus measured top-level ' + moduleFocus.top_level + ' vs ledger ' + ledger.module_focused.pass);
const web3Txt = readText(absOf(path.join(ev, 'h07f-storage-web3-tests.txt')));
const web3Pass = Number((web3Txt.match(/pass (\d+)/) || [])[1]);
const web3Fail = Number((web3Txt.match(/fail (\d+)/) || [])[1]);
assert('web3-agrees', web3Pass === ledger.web3.pass && web3Fail === 0, 'web3 log says pass ' + web3Pass + ' fail ' + web3Fail + ' vs ledger ' + JSON.stringify(ledger.web3));

// Contract and playbook must still say true things after this rounds doc edits, which happened after the
// battery: the two literals the battery pinned, plus the stale-phrase list, plus link integrity.
const contract = readText(absOf('docs/active/api/project-files.md'));
const playbook = readText(absOf('docs/active/architecture/resourcefs-agent-playbook.md'));
const pointer = readText(absOf('docs/active/api/contract.md'));
const stalePhrases = ['目录表尚不存在', '条目表无 ID 列与其位置主键', 'directory.go:129', 'directory.go:141-145', 'directory.go:72', 'directory.go:78-84', 'directory.go:174'];
const mustSay = ['0043_project_file_directory_identity.sql:7-21,26-37,40-41,44-46,48-49,53-55', 'directory.go:135', 'directory.go:147-151', 'directory.go:180', '同文件 `:190`', 'directory.go:87-94', 'directory.go:43-45', 'directory.go:37-41', 'directory.go:16-18,30-35,46,78', 'CountPendingProjectFileChanges', '`CurrentSchemaVersion` 同步为 43'];
assert('contract-still-says-what-is-true', stalePhrases.filter((p) => contract.includes(p)).length === 0 && mustSay.filter((p) => !contract.includes(p)).length === 0, 'stale ' + stalePhrases.filter((p) => contract.includes(p)).length + ', missing ' + mustSay.filter((p) => !contract.includes(p)).length);
assert('playbook-literals-and-flags', playbook.includes('第六段：把契约的前置存储补齐') && playbook.includes('**验收：** 每个物理/SQL阶段注入失败后重开可恢复') && playbook.includes('go test -count=1 -p 1 ./...` 13 个包 ok') && playbook.includes('上一段与第四段里的四句快照被本段取代'), 'playbook literals or the corrected regression flags are not all present');
assert('pointer-current', pointer.includes('第 1、2、4 条已于 2026-10-11 落地'), 'contract.md pointer no longer registers the landed prerequisites');
const linkScan = (files) => {
  const broken = [];
  for (const rel of files) {
    const text = readText(absOf(rel));
    for (const m of text.matchAll(/\]\(([^)\s]+)\)/g)) {
      const link = m[1];
      if (/^[a-z]+:|^#/.test(link)) continue;
      if (!fs.existsSync(path.resolve(path.dirname(absOf(rel)), link.split('#')[0]))) broken.push(rel + ' -> ' + link);
    }
  }
  return broken;
};
const brokenAll = linkScan(['docs/active/api/project-files.md', 'docs/active/api/contract.md', 'docs/active/architecture/resourcefs-agent-playbook.md', 'docs/active/issues/backend-project-filesystem-progress.md', 'docs/active/project-state/HANDOFF.md', 'docs/active/project-state/history/2026-10-11-h07-directory-identity-storage-session-summary.md']);
const brokenThisRound = brokenAll.filter((l) => !l.includes('docs/active/project-state/HANDOFF.md -> ../tests/evidence/workbench-2026-10-08/'));
assert('links-in-docs-this-round-wrote', brokenThisRound.length === 0, 'unresolved relative links: ' + brokenThisRound.join(' | '));

// Applied migrations: unchanged since the battery, by hash and by mtime ordering against 0043.
const appliedHashNow = {}; const appliedMtimeNow = {};
for (const name of Object.keys(ledger.applied_migration_sha256)) {
  const abs = absOf('apps/server/internal/store/migrations/' + name);
  appliedHashNow[name] = sha(fs.readFileSync(abs));
  appliedMtimeNow[name] = fs.statSync(abs).mtime.toISOString();
}
const driftedApplied = Object.keys(ledger.applied_migration_sha256).filter((n) => appliedHashNow[n] !== ledger.applied_migration_sha256[n] || appliedMtimeNow[n] !== ledger.applied_migration_mtime[n]);
assert('applied-migrations-unchanged-since-battery', driftedApplied.length === 0 && Object.keys(appliedHashNow).length === 8, 'applied migrations that moved since the battery: ' + driftedApplied.join(', '));
const migration0043 = absOf('apps/server/internal/store/migrations/0043_project_file_directory_identity.sql');
// Compared as epoch numbers, the way the battery compares them: Math.max over ISO strings yields NaN, and
// every comparison against an Invalid Date is false, so the check would have failed on a tree that is fine.
const own43 = new Date(ledger.own_migration_write_mtime).getTime();
const rewrittenNow = Object.keys(appliedMtimeNow).filter((n) => new Date(appliedMtimeNow[n]).getTime() >= own43);
const newestApplied = Object.values(appliedMtimeNow).reduce((a, t) => Math.max(a, new Date(t).getTime()), 0);
assert('0043-still-newest-write', rewrittenNow.length === 0 && fs.existsSync(migration0043), 'applied migrations whose mtime is at or after 0043: ' + rewrittenNow.join(', ') + ' (0043 ' + ledger.own_migration_write_mtime + ', newest applied ' + new Date(newestApplied).toISOString() + ')');

// Nothing on the code tree was touched after the first gate ran, so the numbers above describe the shipped bytes.
const firstGate = new Date(ledger.started_at.replace(' ', 'T') + '+08:00');
const touchedAfterFirstGate = Object.keys(backend.source_hashes).filter((key) => {
  const abs = path.join(root, ...key.split('\\'));
  return fs.existsSync(abs) && fs.statSync(abs).mtime > firstGate;
});
assert('code-not-touched-after-the-battery', touchedAfterFirstGate.length === 0, 'code files modified after the first gate: ' + touchedAfterFirstGate.slice(0, 5).join(', '));

// Implementation is still absent. The route census itself is inherited from the battery, but the absence
// of a project-files route is re-measured here from the handlers directory rather than trusted.
const httpapiDir = 'apps/server/internal/httpapi';
const routeFiles = fs.readdirSync(absOf(httpapiDir)).filter((f) => f.endsWith('.go'));
const projectFilesRouteLit = routeFiles.filter((f) => readText(absOf(path.join(httpapiDir, f))).includes('project-files'));
const projectFilesRouteFile = fs.existsSync(absOf(httpapiDir + '/routes_project_files.go'));
const web3ApiFile = fs.existsSync(absOf('apps/web3/src/api/projectFiles.ts'));
const routeCensus = Number(ledger.route_census_total);
assert('still-not-implemented', !projectFilesRouteFile && !web3ApiFile && projectFilesRouteLit.length === 0 && Number(ledger.project_file_routes_registered) === 0, 'routes_project_files.go exists: ' + projectFilesRouteFile + ', projectFiles.ts exists: ' + web3ApiFile + ', handler files mentioning project-files: ' + projectFilesRouteLit.join(', ') + ', registered project-file routes: ' + ledger.project_file_routes_registered);
const serviceText = readText(absOf('apps/server/internal/service/project_files.go'));
const newServiceMethods = ['CreateProjectFile', 'ReadProjectFile', 'SaveProjectFile', 'MoveProjectFile', 'DeleteProjectFile', 'ProjectFileMeta', 'ListProjectFileEntries', 'PollProjectFileChanges'].filter((m) => new RegExp('func \\(a \\*API\\) ' + m + '\\b').test(serviceText));
const sharedDb = path.join(process.env.LOCALAPPDATA || '', 'Temp', 'mpack-data', 'mpackstation.db');
const sharedStat = fs.statSync(sharedDb);
assert('shared-database-untouched', sharedStat.size === ledger.shared_database.size && sharedStat.mtime.toISOString() === ledger.shared_database.mtime, 'shared database changed: size ' + sharedStat.size + ' mtime ' + sharedStat.mtime.toISOString());

// Stamp alignment across the eight places that must carry one timestamp.
const progressText = readText(absOf('docs/active/issues/backend-project-filesystem-progress.md'));
const handoffText = readText(absOf('docs/active/project-state/HANDOFF.md'));
const historyText = readText(absOf('docs/active/project-state/history/2026-10-11-h07-directory-identity-storage-session-summary.md'));
const stamps = {
  checkpoint_updated_at: parsed.checkpoint.updated_at === localIso,
  task_updated_at: task.updated_at === localIso,
  handoff_top_block: handoffText.split(/\r?\n/)[2] === '## 当前实施会话 · ' + stamp,
  progress_header: progressText.includes('最近更新时间：' + stamp),
  progress_latest_bullet: progressText.includes('- ' + stamp + '：H07第六段'),
  progress_latest_stage_record: progressText.includes('## 本轮阶段记录 · ' + stamp),
  history_title: historyText.split(/\r?\n/)[0] === '# H07 目录与条目身份存储阶段报告 · ' + stamp,
  ledger_stamp: ledger.stamp === stamp,
};
assert('stamps-aligned', Object.values(stamps).every(Boolean), 'stamp positions failing: ' + Object.keys(stamps).filter((k) => !stamps[k]).join(', '));

// ---------- 4. the worktree, measured with this file about to exist ----------
const gitStatus = () => execFileSync('git', ['status', '--porcelain', '-uall'], { cwd: root, encoding: 'utf8' }).replace(/\r\n/g, '\n').split('\n').filter(Boolean);
const staged = execFileSync('git', ['diff', '--cached', '--name-only'], { cwd: root, encoding: 'utf8' }).trim().split('\n').filter(Boolean);
const headNow = execFileSync('git', ['rev-parse', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
const branchNow = execFileSync('git', ['branch', '--show-current'], { cwd: root, encoding: 'utf8' }).trim();
const pathOf = (row) => row.slice(3);
// This very record does not exist yet when the directory is listed, so it has to be declared rather than
// discovered — otherwise the close proof would report its own output as a change nobody explained.
const closeRel = ev + '/h07f-storage-post-checkpoint-verification.json';
const known = new Set([...codeFiles, ...docFiles, ...fs.readdirSync(evAbs).map((f) => ev + '/' + f), ...evidenceFilesAtOne, closeRel]);
const measureWorktree = () => {
  const list = gitStatus();
  const added = list.filter((r) => !priorPorcelain.includes(r)).map(pathOf);
  const removed = priorPorcelain.filter((r) => !list.includes(r)).map(pathOf);
  return { list, added, removed, unexplained: added.filter((p) => !known.has(p)) };
};

// Write the record once without the worktree block, then measure, then refresh state.json, then rewrite it
// with the measured numbers. The second write is the same path, so the tree does not change again.
const closePath = absOf(closeRel);
const nowStamp = () => new Date(Date.now() + 8 * 3600 * 1000).toISOString().replace('T', ' ').slice(0, 19);
const baseProof = {
  timestamp: nowStamp(),
  timezone: 'Asia/Hong_Kong',
  round: 'H07 slice six - contract prerequisite storage (migration 0043, DirectoryPage.Total, CountPendingProjectFileChanges)',
  checkpoint: parsed.checkpoint.id,
  task_index: taskIndex,
  task_id: task.id,
  round_stamp: stamp,
  gate_window: ledger.window,
  gates_total: ledger.gates_total,
  gates_all_zero: ledger.gates.every((r) => r.exit === 0),
  gates_command_rows: commandRows.length,
  gates_assertion_rows: assertionRows.length,
  gate_logs: logFiles,
  proofs,
  focused_counts: { store: storeFocus, module: moduleFocus, ledger_store: ledger.store_focused, ledger_module: ledger.module_focused, web3: { pass: web3Pass, fail: web3Fail, ledger: ledger.web3 } },
  doc_gates_after_the_battery: {
    note: 'this round edited the contract and the playbook after the battery finished, so the assertions that read those two files were re-evaluated here rather than only inherited from the ledger',
    contract_stale_phrases: stalePhrases.filter((p) => contract.includes(p)),
    contract_missing_needles: mustSay.filter((p) => !contract.includes(p)),
    contract_sha256: sha(fs.readFileSync(absOf('docs/active/api/project-files.md'))),
    contract_sha256_at_battery: ledger.contract_doc_sha256,
    contract_unchanged: sha(fs.readFileSync(absOf('docs/active/api/project-files.md'))) === ledger.contract_doc_sha256,
    playbook_sha256: sha(fs.readFileSync(absOf('docs/active/architecture/resourcefs-agent-playbook.md'))),
    playbook_literals: [playbook.includes('第六段：把契约的前置存储补齐'), playbook.includes('**验收：** 每个物理/SQL阶段注入失败后重开可恢复'), playbook.includes('上一段与第四段里的四句快照被本段取代'), playbook.includes('go test -count=1 -p 1 ./...` 13 个包 ok')],
    pointer_literal: pointer.includes('第 1、2、4 条已于 2026-10-11 落地'),
  },
  broken_links: { all_in_docs_read: brokenAll, inherited: brokenAll.filter((l) => l.includes('workbench-2026-10-08')), written_this_round: brokenThisRound },
  applied_migrations: { count: Object.keys(appliedHashNow).length, hashes: appliedHashNow, mtimes: appliedMtimeNow, drifted_since_battery: driftedApplied, newest_write: '0043_project_file_directory_identity.sql', newest_write_mtime: fs.statSync(migration0043).mtime.toISOString() },
  code_freshness: { first_gate_at: ledger.started_at, code_files_modified_after_the_first_gate: touchedAfterFirstGate },
  implementation_facts: {
    route_census_total: routeCensus,
    project_file_routes_registered: Number(ledger.project_file_routes_registered),
    routes_project_files_go_exists: projectFilesRouteFile,
    web3_project_files_ts_exists: web3ApiFile,
    new_service_methods_present: newServiceMethods,
    current_schema_version_in_source: backend.schema_version_after,
    migration_files: 43,
  },
  shared_database: { path: sharedDb, size: sharedStat.size, mtime: sharedStat.mtime.toISOString(), opened: false, migrated: false, written: false, at_battery: ledger.shared_database },
  attribution: {
    this_round_files_backend: backend.this_round_files.length,
    this_round_files_frontend: frontend.this_round_files.length,
    changed_by_others: backend.changed_by_others,
    added_by_others: backend.added_by_others,
    changed_since_prior_round_by_others: backend.changed_since_prior_round_by_others,
    added_since_prior_round_by_others: backend.added_since_prior_round_by_others,
    this_round_files_not_in_prior_delta: backend.this_round_files_not_in_prior_delta,
    others_untouched: backend.others_untouched,
    fingerprint_record_timestamp: backend.timestamp,
    gates_replayed_for_this_record: backend.gates_replayed_for_this_record,
  },
  stamp_alignment: stamps,
  assertion_failures: errors,
};
fs.writeFileSync(closePath, JSON.stringify({ ...baseProof, worktree: 'measured below, after this file exists' }, null, 2) + '\n', 'utf8');
const first = measureWorktree();
parsed.repository.status_porcelain = first.list;
parsed.repository.working_tree_fingerprint = worktreeFingerprint(first.list);
parsed.repository.staged_paths = staged;
parsed.repository.working_tree_clean = first.list.length === 0;
writeState();
const second = measureWorktree();
const closeClaim = 'H07第六段的收尾核验（本条就是它写的记录）：state.json先按原格式回写——CRLF、两空格缩进、逐字节往返一致，回写前断言旧的工作树指纹确实等于`sha256:`＋对旧`status_porcelain`列表按`\\n`连接求出的哈希（能复现才说明下面写的新指纹是同一函数作用于同一数据，不是从别处抄来的数），任务`task-9e6b402b`在第' + taskIndex + '项。逐项重测而不是继承电池结论：两份源码指纹记录里的' + proofs.reduce((a, p) => a + p.hashes_rechecked, 0) + '个文件路径按记录各自的`selection_rule`（后端相对仓库根、前端相对`apps/web3`）重新打开求哈希，与记录逐字节相符且一个不缺；台账' + ledger.gates.length + '行按命令行' + commandRows.length + '／断言行' + assertionRows.length + '重新分类并对上两份记录，最后一行是DONE、' + ledger.gates_total + '行全部exit=0；13条命令日志逐条在盘、没有无人认领的日志；store定向从日志本身重数为顶层' + storeFocus.top_level + '项／`--- PASS`' + storeFocus.pass_lines + '行／FAIL ' + storeFocus.fail + '／SKIP ' + storeFocus.skip + '，模块定向' + moduleFocus.top_level + '项，web3从日志解析pass ' + web3Pass + '／fail ' + web3Fail + '；本轮在电池之后还改了契约与playbook，因此读这两份文件的断言在这里重跑（契约陈旧短语' + stalePhrases.filter((p) => contract.includes(p)).length + '条命中、应有说法' + mustSay.filter((p) => !contract.includes(p)).length + '条缺失，playbook四条字面量全在，`contract.md`指针在，六份文档相对链接里本轮写下的未解析' + brokenThisRound.length + '条）；八份已应用迁移的SHA-256与mtime相对电池记录漂移' + driftedApplied.length + '个、且都早于0043的写入时刻；本轮声明的代码文件没有一个在第一道门禁之后被改；`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`仍不存在，且`apps/server/internal/httpapi`目录里' + routeFiles.length + '份`.go`中把`project-files`字面量写出来的文件为' + projectFilesRouteLit.length + '个（这条是此刻重测，不是继承台账那个137／0）；共享开发库`%TEMP%\\mpack-data\\mpackstation.db`此刻size与mtime与电池记录一致（仍然只`stat`）。八处时间戳对齐为真。工作树：staged ' + staged.length + '、HEAD`' + headNow.slice(0, 7) + '`与分支`' + branchNow + '`未变，porcelain `-uall`此刻' + second.list.length + '行（电池时' + porcelainCountAtBattery + '行，差值就是本轮收尾自己新写的文档与证据文件），相对上一段state登记的' + priorPorcelain.length + '行新增' + second.added.length + '条、其中本轮不能解释的' + second.unexplained.length + '条、消失' + second.removed.length + '条。' + (errors.length === 0 ? '全部断言通过，失败0条。' : '断言失败' + errors.length + '条并逐条记在记录里。') + '本记录对代码树只读：不构建、不测试、不开库、不staged，写出的只有state.json、两份指纹记录（经记录器）、记录器自己的console日志和本文件。';
for (const entry of [{ type: 'validation', level: 'observed', claim: closeClaim, source: closeRel }]) {
  if (!task.evidence.some((e) => e.source === entry.source)) task.evidence.push(entry);
}
if (!task.related_files.includes(closeRel)) task.related_files.push(closeRel);
writeState();
const closeJson = {
  ...baseProof,
  worktree: {
    porcelain_count: second.list.length,
    porcelain_count_at_battery: porcelainCountAtBattery,
    staged_count: staged.length,
    head: headNow,
    branch: branchNow,
    fingerprint: parsed.repository.working_tree_fingerprint,
    fingerprint_prior_value: priorFingerprint,
    fingerprint_reproduces_from_the_stored_list: worktreeFingerprint(second.list) === parsed.repository.working_tree_fingerprint,
    fingerprint_algorithm: 'sha256 over the `git status --porcelain -uall` lines joined with \\n, rendered as 64 lowercase hex characters behind a `sha256:` prefix, which is the form the state file already carried; the prior value is re-derived from the list the file carried before this round wrote it, so both the algorithm and the value it produced are checked rather than copied',
    added_since_prior_state: second.added,
    added_not_explained_by_this_round: second.unexplained,
    disappeared_since_prior_state: second.removed,
    path_set_stable_across_the_two_writes_of_this_file: JSON.stringify(first.list) === JSON.stringify(second.list),
  },
  state_json: {
    checkpoint_id: parsed.checkpoint.id,
    task_index: taskIndex,
    task_updated_at: task.updated_at,
    evidence_entries_after_this_round: task.evidence.length,
    related_files_after_this_round: task.related_files.length,
    repository_structure: parsed.repository.structure,
    summary_length: task.summary.length,
    note_length: parsed.checkpoint.note.length,
    first_action_length: parsed.next_session.first_action.length,
    on_disk_reloaded: (() => {
      const text = readText(absOf(stateRel));
      const re = JSON.parse(text);
      return {
        byte_format_round_trip: JSON.stringify(re, null, 2).replace(/\n/g, '\r\n') + '\r\n' === text,
        close_claim_present: re.tasks[taskIndex].evidence.some((e) => e.source === closeRel),
        evidence_entries_on_disk: re.tasks[taskIndex].evidence.length,
        related_files_on_disk: re.tasks[taskIndex].related_files.length,
        fingerprint_matches_memory: re.repository.working_tree_fingerprint === parsed.repository.working_tree_fingerprint,
        fingerprint_reproducible_on_disk: worktreeFingerprint(re.repository.status_porcelain) === re.repository.working_tree_fingerprint,
        porcelain_rows_on_disk: re.repository.status_porcelain.length,
      };
    })(),
  },
};
fs.writeFileSync(closePath, JSON.stringify(closeJson, null, 2) + '\n', 'utf8');
const third = measureWorktree();
const finalCheck = {
  path_set_still_stable: JSON.stringify(second.list) === JSON.stringify(third.list),
  added_all_explained: third.unexplained.length === 0,
  nothing_disappeared: third.removed.length === 0,
  assertions_failed: errors.length,
};
console.log(JSON.stringify(finalCheck, null, 1));
console.log('close json worktree count ' + closeJson.worktree.porcelain_count + ' (battery saw ' + porcelainCountAtBattery + '), added ' + second.added.length + ' explained ' + (second.added.length - second.unexplained.length) + ' unexplained ' + second.unexplained.length);
if (third.list.length !== closeJson.worktree.porcelain_count) {
  console.log('WARNING: the tree changed again after the close record was written: ' + third.list.length);
}
if (errors.length) { console.error('ASSERTION FAILURES\n' + errors.join('\n')); process.exit(1); }
console.log('CLOSE OK ' + nowStamp());

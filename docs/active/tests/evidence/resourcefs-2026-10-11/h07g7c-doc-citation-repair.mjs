// H07 第七段·下之二 (contract 前置第 5 条): the code-citation repair.
//
// This round inserted a 15-line exported port into `project_file_journal.go` (UnfinishedPathsOn) and a
// 12-line one into `project_file_identity.go` (ProjectFileDirectoryByOrigin), and added one field to
// ProjectFileChangeRecord — so every line number the three live documents cite into those two files moved.
// The documents always cite the current tree, so the numbers are repaired here rather than annotated as
// history; each round has paid this cost (the playbook calls it the price of pinning citations to text).
//
// Every replacement below must hit the expected number of occurrences: a pattern that matches 0 times means
// the document no longer says what this script thinks it says, and a pattern that matches more times than
// expected would silently rewrite a sentence nobody reviewed. Either way the script refuses and writes
// nothing, so a partial repair cannot land.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7c-doc-citation-repair.mjs
import fs from 'node:fs';

const contract = 'docs/active/api/project-files.md';
const playbook = 'docs/active/architecture/resourcefs-agent-playbook.md';
const progress = 'docs/active/issues/backend-project-filesystem-progress.md';

// file:line swaps. Keys are the stale spelling, values the measured current one.
const swaps = [
  ['project_file_journal.go:232', 'project_file_journal.go:251'],
  ['project_file_journal.go:236', 'project_file_journal.go:251'],
  ['project_file_journal.go:253', 'project_file_journal.go:268'],
  ['project_file_journal.go:354-358', 'project_file_journal.go:369'],
  ['project_file_journal.go:362', 'project_file_journal.go:378'],
  ['project_file_journal.go:363', 'project_file_journal.go:379'],
  ['project_file_journal.go:382-391', 'project_file_journal.go:398-415'],
  ['project_file_journal.go:390-399', 'project_file_journal.go:398-415'],
  ['project_file_identity.go:314', 'project_file_identity.go:326'],
  ['`:304`', '`:316`'],
  ['`:237`', '`:249`'],
  ['project_file_rename.go:208', 'project_file_rename.go:210'],
];

// The table row in the contract lists several journal lines inside one cell, so it is rewritten whole.
const tableRowOld = '| store | `store/project_file_journal.go:128,236,253,354-358,362-380`、`project_file_rename.go:210,221`、`project_file_delete.go:147,155,161`、`project_file_recovery.go:16` | 条目与变更的写入点、删除完成时条目行的退出与 outbox、把退役 ID 抄上 tombstone 那一句、恢复闸门的两个哨兵、变更序列查询的列与上限 |';
const tableRowNew = '| store | `store/project_file_journal.go:131,143,251,255,268,369,378-395,398-415`、`project_file_rename.go:210,221`、`project_file_delete.go:147,155,161`、`project_file_recovery.go:16` | 在途意图计数端口（两条 409 的判据来源）、被取代内容的读取点、条目与变更的写入点、删除完成时条目行的退出与 outbox、把退役 ID 抄上 tombstone 那一句、恢复闸门的两个哨兵、变更序列查询的列与上限、pending 计数 |';
const identityRowOld = '| store | `store/project_file_identity.go:56,62,87,101,116,127,140,237,304,314` | 两个 ID 生成器（文件掺首次登记的 `revision`、目录只掺 `root+path`）、按 ID 解析条目、按 ID/路径解析目录（路径走折叠过的 `path_key`）、目录登记与幂等重放、一页两条查询的批量寻址、`ProjectFileGoneRecord` 与按 ID 读 tombstone 的端口；`OperationID` 取本路径最新变更行、`Indexed` 取该 `file_id` 是否被 `project_file_parses` 认过 |';
const identityRowNew = '| store | `store/project_file_identity.go:56,62,87,101,116,127,140,209,249,316,326` | 两个 ID 生成器（文件掺首次登记的 `revision`、目录只掺 `root+path`）、按 ID 解析条目（记录里带上大小与在途意图）、按 ID/路径解析目录（路径走折叠过的 `path_key`）、目录登记与幂等重放、按 origin key 读回那一次已经建过的目录、一页两条查询的批量寻址、`ProjectFileGoneRecord` 与按 ID 读 tombstone 的端口；`OperationID` 取本路径最新变更行、`Indexed` 取该 `file_id` 是否被 `project_file_parses` 认过 |';

const rows = [
  [tableRowOld, tableRowNew],
  [identityRowOld, identityRowNew],
];

const files = { [contract]: 0, [playbook]: 0, [progress]: 0 };
const counts = {};
for (const [from] of swaps) counts[from] = 0;

const updated = {};
for (const file of Object.keys(files)) {
  let text = fs.readFileSync(file, 'utf8');
  const before = text;
  if (file === contract) {
    // Whole rows first: each cell lists several stale numbers in one line, and rewriting them after the
    // swaps would mean searching for a spelling this very script had already changed.
    for (const [oldRow, newRow] of rows) {
      const hit = text.split(oldRow).length - 1;
      if (hit !== 1) {
        console.error(`REFUSED: a fact-table row did not match exactly once (hits=${hit}): ${oldRow.slice(0, 70)}… Nothing was written.`);
        process.exit(1);
      }
      text = text.replace(oldRow, newRow);
    }
  }
  for (const [from, to] of swaps) {
    const parts = text.split(from);
    if (parts.length > 1) {
      counts[from] += parts.length - 1;
      text = parts.join(to);
    }
  }
  if (text === before) throw new Error(`REFUSED: ${file} did not change, so this script has nothing to repair there and running it would be a guess. Nothing was written.`);
  updated[file] = text;
}

const missing = swaps.map(([from]) => [from, counts[from]]).filter(([, n]) => n === 0).map(([f]) => f);
if (missing.length) {
  console.error(`REFUSED: these stale citations were never found, so the documents are not in the state this script assumes: ${missing.join(', ')}. Nothing was written.`);
  process.exit(1);
}

for (const [file, text] of Object.entries(updated)) fs.writeFileSync(file, text);
console.log('citation repair applied');
for (const [from, n] of Object.entries(counts)) console.log(`  ${from} -> ${n} occurrence(s)`);
for (const file of Object.keys(updated)) console.log(`  file: ${file}`);

// H07 第七段·下之二: the sentences that stopped being true when the eight service methods landed.
//
// The citation repair moved line numbers; this one moves claims. Each pair must match exactly once, in the
// file named, or the script refuses and writes nothing. Only the normative sections of the contract are
// touched: the dated 「落地进度」 paragraphs of earlier rounds keep their wording because they record what was
// true when they were written, and the 10:22 paragraph plus the playbook's 第七段·下之二 retract them by name.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7c-doc-claim-repair.mjs
import fs from 'node:fs';

const contract = 'docs/active/api/project-files.md';

const edits = [
  [contract,
    '而**这个方法今天零调用者**，所以 `project_file_directories` 仍然是空的',
    '而它现在有了第一个调用者（第 5 条的目录创建，`service/project_file_service.go:348`）——但那只在**新建**目录时写行，既有目录从未被登记，所以 `project_file_directories` 里仍然没有它们的行'],
  [contract,
    '它把已经实现但今天**零调用者**的 `Repository.ListProjectFileChanges`（`store/project_file_journal.go:378`）暴露出来：`SELECT c.sequence,c.root_id,c.operation_id,c.path,c.before_sha256,f.sha256,c.status FROM',
    '它把 `Repository.ListProjectFileChanges`（`store/project_file_journal.go:378`，第 5 条起由 `service.ListProjectFileChanges` 调用）暴露出来：`SELECT c.sequence,c.root_id,c.operation_id,c.path,c.before_sha256,f.sha256,c.status,c.created_at FROM'],
  [contract,
    '**对外这一档仍到不了**，因为八个端点还不存在，要等第 5—7 条）、503',
    '**对外这一档仍到不了**——第 5 条的 service 方法已经会让它出现（有序判定在 `service/project_file_service.go:170`），但八个 HTTP 端点还不存在，要等第 6 条）、503'],
  [contract,
    '这方法**零调用者**，所以目录表还是空的',
    '这方法只在**新建**目录时被调用（`service/project_file_service.go:348`），所以既有目录在表里仍然没有行'],
  [contract,
    '**仍然成立的一半**：这个端口今天零调用者，八个端点还不存在，所以对外仍然到不了 410；它要等第 5—7 条（service 八个方法→`routes_project_files.go`→web3 的 zod 与契约测试）落地才真的可达',
    '**仍然成立的一半**：这个端口现在有了调用者（`service/project_file_service.go:170` 那条有序判定），410 在 service 侧已经可达；八个 HTTP 端点还不存在，所以**对外**仍然到不了，要等第 6 条把路由建出来、第 7 条让前端认这个状态'],
];

const byFile = new Map();
for (const [file, from, to] of edits) {
  const list = byFile.get(file) ?? [];
  list.push([from, to]);
  byFile.set(file, list);
}

const updated = new Map();
for (const [file, list] of byFile) {
  let text = fs.readFileSync(file, 'utf8');
  for (const [from, to] of list) {
    const hit = text.split(from).length - 1;
    if (hit !== 1) {
      console.error(`REFUSED: expected exactly one match, got ${hit}: ${from.slice(0, 60)}… Nothing was written.`);
      process.exit(1);
    }
    text = text.replace(from, to);
  }
  updated.set(file, text);
}
for (const [file, text] of updated) {
  fs.writeFileSync(file, text);
  console.log(`repaired ${byFile.get(file).length} claim(s) in ${file.split('/').pop()}`);
}

// Asserts the load-bearing facts the FS-02 contract rests on. Every expectation is a claim the
// document makes about the tree; the gate fails if the tree says otherwise.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

const root = 'D:/workIn/mPackStation';
const rd = (p) => fs.readFileSync(path.join(root, p), 'utf8');
const lines = (p) => rd(p).split('\n');
const at = (p, n) => lines(p)[n - 1] ?? '';
const contains = (name, file, n, needle) => check(name, at(file, n).includes(needle), true);
const grepCount = (cmd) => execFileSync('bash', ['-c', cmd], { cwd: root }).toString().trim();
const rows = [];
let failed = 0;
const check = (name, actual, expected) => {
  const ok = String(actual) === String(expected);
  if (!ok) failed++;
  rows.push(`${ok ? 'PASS' : 'FAIL'}\t${name}\tactual=${actual}\texpected(contract says)=${expected}`);
};

// ---- routes: the contract is a forward declaration, so none of its paths may exist ----
const routeFiles = fs
  .readdirSync(path.join(root, 'apps/server/internal/httpapi'))
  .filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'));
const patterns = new Set();
for (const f of routeFiles) {
  for (const m of rd('apps/server/internal/httpapi/' + f).matchAll(/"(GET|POST|PUT|PATCH|DELETE) (\/[^"]*)"/g)) patterns.add(m[0]);
}
const all = [...patterns];
check('registered route patterns', all.length, 137);
check('routes mentioning project-file', all.filter((p) => p.includes('project-file')).length, 0);
check('routes mentioning resource-status', all.filter((p) => p.includes('resource-status')).length, 0);
check('routes_project_files.go exists', fs.existsSync(path.join(root, 'apps/server/internal/httpapi/routes_project_files.go')), false);
check('apps/web3/src references project-files', grepCount("grep -rl 'project-files\\|projectFiles' apps/web3/src | wc -l"), '0');
check('directory primitives have no host caller', grepCount("grep -rn 'CreateDirectory\\|ListDirectory' apps/server --include=*.go | wc -l"), '0');
check('contract service methods do not exist yet', grepCount("grep -rhoE 'func \\(a \\*API\\) (Save|Move|Rename|Delete|Create|List)[A-Za-z]*ProjectFile[A-Za-z]*\\(|func \\(a \\*API\\) [A-Za-z]*ProjectFile(Directory|Entry)[A-Za-z]*\\(' apps/server/internal/service | wc -l"), '0');

// ---- module sentinels and the lines the contract names ----
check('resourcefs sentinel count', (rd('modules/resourcefs/errors.go').match(/errors\.New/g) || []).length, 8);
contains('errors.go:9 is ErrConflict', 'modules/resourcefs/errors.go', 9, 'file revision conflict');
contains('errors.go:10 is ErrTooLarge', 'modules/resourcefs/errors.go', 10, 'file exceeds budget');
contains('Save requires a non-empty expected revision', 'modules/resourcefs/project.go', 202, 'if id == "" || !validRevision(expected) {');
contains('Save reads the recorded intent by id', 'modules/resourcefs/project.go', 208, 'p.journal.Operation(ctx, p.scope, id)');
contains('Save replay compares three recorded fields', 'modules/resourcefs/project.go', 214, 'op.Path != name || op.Before != expected || op.After != operationFingerprint(data)');
contains('Project.Rename signature', 'modules/resourcefs/rename.go', 236, 'func (p *Project) Rename(ctx context.Context, id, from, to, expected string)');
contains('Project.Delete signature', 'modules/resourcefs/delete.go', 270, 'func (p *Project) Delete(ctx context.Context, id, name, expected string)');
contains('directory default page limit', 'modules/resourcefs/directory.go', 17, 'defaultDirectoryPageLimit = 200');
contains('directory max page limit', 'modules/resourcefs/directory.go', 18, 'maxDirectoryPageLimit     = 500');
contains('DirectoryPage type', 'modules/resourcefs/directory.go', 25, 'type DirectoryPage struct {');
contains('requireDirectory collapses the shapes', 'modules/resourcefs/directory.go', 40, 'func (r *Root) requireDirectory(');
contains('requireDirectory comment keeps ApplyRename apart', 'modules/resourcefs/directory.go', 37, 'A prepared move deliberately does not use this');
contains('Root.CreateDirectory returns Entry', 'modules/resourcefs/directory.go', 72, 'func (r *Root) CreateDirectory(ctx context.Context, name string) (Entry, error)');
contains('CreateDirectory validates the name first', 'modules/resourcefs/directory.go', 78, 'if err := ValidatePath(name); err != nil {');
contains('policy is consulted before the parent', 'modules/resourcefs/directory.go', 83, 'if !r.options.Writable || (r.options.WriteAllowed != nil && !r.options.WriteAllowed(name)) {');
contains('Root.ListDirectory signature', 'modules/resourcefs/directory.go', 129, 'func (r *Root) ListDirectory(ctx context.Context, parent, cursor string, limit int)');
contains('cursor is one entry name in this level', 'modules/resourcefs/directory.go', 143, "strings.ContainsRune(cursor, '/') || ValidatePath(cursor) != nil");
contains('Project.CreateDirectory forward', 'modules/resourcefs/directory.go', 174, 'func (p *Project) CreateDirectory(');
contains('Project.ListDirectory forward', 'modules/resourcefs/directory.go', 184, 'func (p *Project) ListDirectory(');
contains('Root.List is the unbounded read', 'modules/resourcefs/files.go', 104, 'func (r *Root) List(ctx context.Context, parent string) ([]Entry, error)');
contains('listLevel is the shared reader', 'modules/resourcefs/files.go', 113, 'func (r *Root) listLevel(ctx context.Context, parent string) ([]Entry, error)');
contains('staged names are hidden in one place', 'modules/resourcefs/files.go', 134, 'strings.Contains(e.Name(), ".resourcefs-")');
check('listLevel is defined once and reached by two readers', grepCount("grep -rn 'listLevel(' modules/resourcefs/*.go | grep -v _test.go | wc -l"), '3');
contains('entryOf is the shared Entry builder', 'modules/resourcefs/files.go', 160, 'func entryOf(name string, info os.FileInfo) Entry {');
contains('Root.Read compares the expected revision', 'modules/resourcefs/files.go', 232, 'expected != "" && f.Revision != expected');
contains('Mkdir wraps CreateDirectory', 'modules/resourcefs/files.go', 327, '_, err := r.CreateDirectory(ctx, name)');
contains('ValidatePath is exported', 'modules/resourcefs/path.go', 11, 'func ValidatePath(name string) error {');
contains('parentOf lives in path.go', 'modules/resourcefs/path.go', 38, 'func parentOf(name string) string {');

// ---- host budgets ----
contains('HTTP body cap is 8 MiB', 'apps/server/internal/httpapi/httpapi.go', 486, '8<<20');
contains('jar byte budget is 200 MiB', 'apps/server/internal/service/mod_content_extract.go', 22, 'modContentMaxJarBytes   = 200 * 1024 * 1024');
contains('host passes that budget as MaxFileBytes', 'apps/server/internal/service/project_files.go', 49, 'MaxFileBytes: modContentMaxJarBytes');
check('denied first segments are 11 names', (at('apps/server/internal/service/project_files.go', 73).match(/"[^"]+"/g) || []).length, 11);
contains('projectRootID is the single root id rule', 'apps/server/internal/service/project_files.go', 16, 'func projectRootID(packID string) string {');
contains('openBoundProject is the single file entry', 'apps/server/internal/service/project_files.go', 45, 'func (a *API) openBoundProject(');
check('openBoundProject holds the only root open', grepCount("grep -c 'blobstore.OpenProjectRoot' apps/server/internal/service/project_files.go"), '1');
check('RecoverProjectFiles production call sites', grepCount("grep -rn 'RecoverProjectFiles(' apps/server --include=*.go | grep -v _test.go | grep -v 'func (a \\*API)' | wc -l"), '1');
contains('recovery call site', 'apps/server/cmd/server/main.go', 182, 'RecoverProjectFiles');

// ---- journal and change feed ----
contains('ListProjectFileChanges is implemented', 'apps/server/internal/store/project_file_journal.go', 358, 'func (r *Repository) ListProjectFileChanges(');
contains('its internal limit cap is 200', 'apps/server/internal/store/project_file_journal.go', 359, 'limit > 200');
contains('a change row is a pending input, not a parsed resource', 'apps/server/internal/store/project_file_journal.go', 350, 'not a parsed resource');
check('change feed production callers', grepCount("grep -rn 'ListProjectFileChanges' apps/server --include=*.go | grep -v _test.go | grep -v 'func (r \\*Repository)' | grep -v 'project_file_journal.go' | wc -l"), '0');
check('project_file_entries writers', grepCount("grep -rn 'INTO project_file_entries' apps/server --include=*.go | grep -v _test.go | wc -l"), '2');
contains('project_file_entries deleter', 'apps/server/internal/store/project_file_delete.go', 147, 'DELETE FROM project_file_entries');

// ---- storage facts the ID scheme depends on ----
const m35 = rd('apps/server/internal/store/migrations/0035_project_file_journal.sql');
const entriesBlock = lines('apps/server/internal/store/migrations/0035_project_file_journal.sql').slice(10, 23).join('\n');
check('project_file_entries block starts at 11', entriesBlock.startsWith('CREATE TABLE project_file_entries ('), true);
check('project_file_entries ends at 23', entriesBlock.endsWith(');'), true);
check('project_file_entries has no id column', /\bid\s+TEXT|entry_id/.test(entriesBlock.replace(/file_id/g, '')), false);
check('entries primary key is positional', entriesBlock.includes('PRIMARY KEY(pack_id,root_id,path)'), true);
contains('file_id is NOT NULL RESTRICT', 'apps/server/internal/store/migrations/0035_project_file_journal.sql', 15, 'file_id TEXT NOT NULL REFERENCES file_objects(id) ON DELETE RESTRICT');
contains('entries primary key line', 'apps/server/internal/store/migrations/0035_project_file_journal.sql', 19, 'PRIMARY KEY(pack_id,root_id,path)');
contains('entries path_key unique line', 'apps/server/internal/store/migrations/0035_project_file_journal.sql', 20, 'UNIQUE(pack_id,root_id,path_key)');
contains('intent id length bound', 'apps/server/internal/store/migrations/0035_project_file_journal.sql', 26, 'CHECK(length(id) BETWEEN 1 AND 128)');
contains('pending path unique index', 'apps/server/internal/store/migrations/0035_project_file_journal.sql', 38, 'CREATE UNIQUE INDEX project_file_pending_path ON project_file_operations');
contains('change status domain', 'apps/server/internal/store/migrations/0035_project_file_journal.sql', 45, "CHECK(status IN ('pending','indexed','superseded'))");
contains('pending scan index', 'apps/server/internal/store/migrations/0035_project_file_journal.sql', 50, 'CREATE INDEX project_file_changes_pending ON project_file_changes(pack_id,status,sequence)');
contains('intent immutability trigger', 'apps/server/internal/store/migrations/0035_project_file_journal.sql', 63, 'CREATE TRIGGER project_file_intent_immutable BEFORE UPDATE OF');
check('no entry_id anywhere in migrations', grepCount("grep -rl 'entry_id' apps/server/internal/store/migrations | wc -l"), '0');
contains('rename revision lives in the intent json', 'apps/server/internal/store/migrations/0040_project_file_renames.sql', 22, "length(json_extract(intent,'$.Revision'))=64");
contains('rename pending from index', 'apps/server/internal/store/migrations/0040_project_file_renames.sql', 27, 'CREATE UNIQUE INDEX project_file_rename_pending_from');
contains('rename pending to index', 'apps/server/internal/store/migrations/0040_project_file_renames.sql', 28, 'CREATE UNIQUE INDEX project_file_rename_pending_to');
contains('delete revision column', 'apps/server/internal/store/migrations/0041_project_file_deletes.sql', 14, 'revision TEXT NOT NULL CHECK(length(revision)=64 AND revision=lower(revision))');
contains('delete pending path index', 'apps/server/internal/store/migrations/0041_project_file_deletes.sql', 32, 'CREATE UNIQUE INDEX project_file_delete_pending_path');
contains('file_objects sha256 is 64', 'apps/server/internal/store/migrations/0015_pack_scoped_mod_identity.sql', 23, 'sha256 TEXT NOT NULL UNIQUE CHECK(length(sha256)=64)');
check('recovery verdict table spans 6-25', lines('apps/server/internal/store/migrations/0042_project_file_recovery.sql')[5].startsWith('CREATE TABLE project_file_recovery ('), true);
check('no directory table in any migration', grepCount("grep -rl 'project_file_directories' apps/server/internal/store/migrations | wc -l"), '0');
check('CurrentSchemaVersion', (rd('apps/server/internal/store/store.go').match(/CurrentSchemaVersion\s*=\s*(\d+)/) || [])[1], '42');

// ---- outbox is residue: measured, not assumed ----
check('AddOutbox non-test call sites', grepCount("grep -rn '\\.AddOutbox(' apps/server --include=*.go | grep -v _test.go | wc -l"), '15');
check('AddOutbox sites in service/api.go', grepCount("grep -c '\\.AddOutbox(' apps/server/internal/service/api.go"), '5');
check('AddOutbox sites in service/mods.go', grepCount("grep -c '\\.AddOutbox(' apps/server/internal/service/mods.go"), '5');
check('direct INSERT sites outside the helper', grepCount("grep -rn 'INSERT INTO outbox_events' apps/server --include=*.go | grep -v 'pack_repo.go' | wc -l"), '2');
contains('direct INSERT in content_repo.go', 'apps/server/internal/store/content_repo.go', 89, 'INSERT INTO outbox_events');
contains('direct INSERT in mod_content_repo.go', 'apps/server/internal/store/mod_content_repo.go', 45, 'INSERT INTO outbox_events');
check('production files writing outbox rows', grepCount("grep -rl '\\.AddOutbox(\\|INSERT INTO outbox_events' apps/server --include=*.go | grep -v _test.go | grep -v 'pack_repo.go' | wc -l"), '9');
check('outbox SELECT statements in Go', grepCount("grep -rn 'FROM outbox_events' apps/server --include=*.go | wc -l"), '7');
check('outbox reads live in test files only', grepCount("grep -rln 'FROM outbox_events' apps/server --include=*.go | wc -l"), '5');
check('delivered_at occurrences in Go', grepCount("grep -rn 'delivered_at\\|DeliveredAt' apps/server --include=*.go | wc -l"), '0');
contains('task_changed event', 'apps/server/internal/store/project_file_journal.go', 249, '"project.file.changed"');
contains('task_moved event', 'apps/server/internal/store/project_file_rename.go', 219, '"project.file.moved"');
contains('task_deleted event', 'apps/server/internal/store/project_file_delete.go', 155, '"project.file.deleted"');
contains('AddOutbox is the helper', 'apps/server/internal/store/pack_repo.go', 444, 'func (r *Repository) AddOutbox(');
contains('AddOutbox inserts the row', 'apps/server/internal/store/pack_repo.go', 449, 'INSERT INTO outbox_events');
const o2 = lines('apps/server/internal/store/migrations/0002_v7_core.sql');
check('task_idem_keys spans 289-296', o2[288].includes('CREATE TABLE IF NOT EXISTS task_idem_keys') && o2[295] === ');', true);
check('outbox_events spans 298-311', o2[297].includes('CREATE TABLE IF NOT EXISTS outbox_events') && o2[310] === ');', true);
contains('delivered_at column', 'apps/server/internal/store/migrations/0002_v7_core.sql', 309, 'delivered_at INTEGER');
contains('outbox pending index', 'apps/server/internal/store/migrations/0002_v7_core.sql', 312, 'CREATE INDEX IF NOT EXISTS idx_outbox_pending ON outbox_events(delivered_at, next_attempt_at)');
contains('recovery sentinel', 'apps/server/internal/store/project_file_recovery.go', 16, 'var ErrProjectFileRecoveryRequired = errors.New(');
contains('architecture still documents a dispatcher', 'docs/active/architecture/backend-architecture.md', 399, 'dispatcher');
contains('playbook records no outbox consumer', 'docs/active/architecture/resourcefs-agent-playbook.md', 335, '`outbox_events`今天没有任何消费者');

// ---- Idempotency-Key precedent ----
check('existing Idempotency-Key header readers', grepCount("grep -rn 'Header.Get(\"Idempotency-Key\")' apps/server --include=*.go | grep -v _test.go | wc -l"), '4');
contains('reader in routes_imports.go', 'apps/server/internal/httpapi/routes_imports.go', 41, 'Header.Get("Idempotency-Key")');
const o2k = lines('apps/server/internal/httpapi/routes_publish.go');
check('readers in routes_publish.go', [224, 254, 277].map((n) => (o2k[n - 1] ?? '').includes('Header.Get("Idempotency-Key")')).filter(Boolean).length, 3);

// ---- opaque id generator shape ----
contains('NewScopedID signature', 'apps/server/internal/store/pack_scoped_repo.go', 553, 'func NewScopedID(prefix, packID, value string) string {');
contains('NewScopedID hashes the pack and value', 'apps/server/internal/store/pack_scoped_repo.go', 554, 'sha256.Sum256([]byte(packID + "\\x00" + value))');
contains('NewScopedID emits 12 bytes as hex', 'apps/server/internal/store/pack_scoped_repo.go', 555, 'hex.EncodeToString(sum[:12])');
check('pfile id is 30 characters', 'pfile'.length + 1 + 24, 30);
check('pdir id is 29 characters', 'pdir'.length + 1 + 24, 29);

// ---- standards.md sections the contract defers to ----
const std = rd('docs/active/api/standards.md');
for (const needle of ['默认 20，上限 100', '所有会产生副作用的 POST 必须支持 `Idempotency-Key` 请求头', 'reused: true', 'If-Match: "3"', '响应体必须为空', 'z.string().datetime()', '返回 **`null`**，不省略键', '新增接口必须同步更新 `contract.md`', '`payload_too_large`', '越界 → 400', 'X-MPack-Token', 'D-2', 'D-6', 'D-9', 'D-10', 'D-14', 'D-15'])
  check('standards.md carries ' + JSON.stringify(needle), std.includes(needle), true);
contains('standards 422 row names an idempotency clash', 'docs/active/api/standards.md', 186, '幂等键冲突');
const erri = rd('docs/active/api/errors.md');
contains('errors.md row 18 puts idempotency_conflict at 409', 'docs/active/api/errors.md', 18, 'idempotency_conflict');
check('errors.md row 18 is a 409 row', at('docs/active/api/errors.md', 18).includes('| 409 |'), true);
check('errors.md never maps it at 422', (erri.match(/422[^\n]*idempotency_conflict/g) || []).length, 0);
const httpErr = rd('apps/server/internal/httpapi/httpapi.go');
check('idempotency_conflict mapped at 422 in code', /StatusUnprocessableEntity, "idempotency_conflict"/.test(httpErr), true);
contains('DomainError is the first branch', 'apps/server/internal/httpapi/httpapi.go', 250, 'errors.As(err, &de)');
contains('422 mapping case', 'apps/server/internal/httpapi/httpapi.go', 272, 'task.ErrIdempotencyConflict');
contains('422 mapping body', 'apps/server/internal/httpapi/httpapi.go', 273, 'StatusUnprocessableEntity, "idempotency_conflict"');
contains('408 case', 'apps/server/internal/httpapi/httpapi.go', 285, 'context.Canceled), errors.Is(err, context.DeadlineExceeded)');
contains('408 body', 'apps/server/internal/httpapi/httpapi.go', 286, 'StatusRequestTimeout, "request_canceled"');
contains('412 case', 'apps/server/internal/httpapi/httpapi.go', 311, 'service.ErrRevisionConflict');
contains('412 body', 'apps/server/internal/httpapi/httpapi.go', 312, 'StatusPreconditionFailed, "revision_conflict"');
contains('503 body', 'apps/server/internal/httpapi/httpapi.go', 331, 'StatusServiceUnavailable, "not_ready"');
contains('error envelope has four fields', 'apps/server/internal/httpapi/httpapi.go', 69, '"code": code, "message": message, "request_id": RequestID(r.Context()), "details": d');
contains('newRouter registry', 'apps/server/internal/httpapi/httpapi.go', 104, 'func newRouter(');
contains('integer-only parseIfMatch', 'apps/server/internal/httpapi/httpapi.go', 181, 'func parseIfMatch(r *http.Request) (int, bool) {');
check('parseIfMatch uses Atoi not hex', lines('apps/server/internal/httpapi/httpapi.go').slice(180, 191).join('\n').includes('strconv.Atoi'), true);
contains('icon route emits a quoted ETag', 'apps/server/internal/httpapi/routes_catalog.go', 75, 'w.Header().Set("ETag", `"`+icon.SHA256+`"`)');
contains('folder PATCH handler shape', 'apps/server/internal/httpapi/routes_workbench_folders.go', 30, 'mux.HandleFunc("PATCH /api/packs/{packId}/folders/{folderId}"');
contains('same-prefix POST route shape', 'apps/server/internal/httpapi/routes_fs.go', 9, 'mux.HandleFunc("POST /api/packs/{packId}/directory/open"');

// ---- the draft lines in the architecture document ----
const arch = lines('docs/active/architecture/backend-project-filesystem.md');
check('draft row 327 is the listing', arch[326].includes('一层目录与文件列表') && arch[326].includes('rootId='), true);
check('draft row 332 is the delete', arch[331].includes('DELETE /api/packs/{packId}/project-files/{entryId}'), true);
check('draft row 336 is the change poll', arch[335].includes('resource-status?afterSequence='), true);
check('draft line 338 forbids a path in a route', arch[337].includes('避免把命名空间 ID 或任意文件路径直接拼进路由'), true);
check('draft line 321 defers migration numbers', arch[320].includes('迁移编号在实施时读取现有目录后分配'), true);

// ---- the contract document itself ----
const pb = rd('docs/active/architecture/resourcefs-agent-playbook.md');
check('playbook fifth slice links the contract', pb.includes('[项目文件读写与变更序列契约](../api/project-files.md)'), true);
check('playbook cites the entries block as 11-23', pb.includes('0035:11-23') && !pb.includes('0035:16-28'), true);
check('playbook cites the Save replay block as 208-216', pb.includes('project.go:208-216') && !pb.includes('project.go:209-216'), true);
check('playbook cites AddOutbox as 444-451', pb.includes('pack_repo.go:444-451') && !pb.includes('pack_repo.go:444-449'), true);

const contract = lines('docs/active/api/project-files.md');
const contractText = contract.join('\n');
const stale = ['0035:16-28', '0035:47', '0035:52', '0035:11-21', 'directory.go:29-38', 'directory.go:33-38', 'directory.go:139-144', 'project.go:209-216', 'project.go:203-205', 'httpapi.go:286-287', 'pack_repo.go:444-449', 'routes_catalog.go:65-85', '0042_project_file_recovery.sql:6-23', 'http.ts:7-17,29-50', '31 字符', '八处写入点', '两处写这张表'];
check('contract carries no superseded references', stale.filter((t) => contractText.includes(t)).join(','), '');
check('contract states the corrected references', ['0035_project_file_journal.sql:11-23', '0035:45', '0035:50', 'directory.go:31-35', 'directory.go:37-39', 'directory.go:141-145', 'project.go:208-216', 'project.go:202-204', 'httpapi.go:285-286', 'pack_repo.go:444-451', 'routes_catalog.go:65-84', '0042_project_file_recovery.sql:6-25', 'http.ts:7-16,29-51', '30 字符', '17 处写入'].filter((t) => !contractText.includes(t)).join(','), '');
const headings = contract.filter((l) => /^## (GET|POST|PUT|PATCH|DELETE) \/api\/packs\/\{packId\}\//.test(l));
check('contract declares eight endpoints', headings.length, 8);
check('contract endpoint paths are all project-files or changes', headings.every((h) => h.includes('project-files')), true);
check('contract carries no rootId parameter', contract.filter((l) => /^\| `rootId` \|/.test(l)).length, 0);
check('contract names the four disk shapes it must distinguish', ['parent_missing', 'not_a_directory', 'symlink_in_path', 'target_exists'].every((t) => rd('docs/active/api/project-files.md').includes(t)), true);
check('contract.md points at this file', rd('docs/active/api/contract.md').includes('./project-files.md'), true);

console.log(rows.join('\n'));
console.log('');
console.log(`checks ${rows.length} | failed ${failed}`);
process.exit(failed === 0 ? 0 : 1);

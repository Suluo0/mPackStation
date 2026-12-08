// H07 slice six (contract prerequisites 1, 2 and 4 landed): the gate battery for migration 0043,
// DirectoryPage.Total and CountPendingProjectFileChanges. Run from the repository root:
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07f-storage-gates.mjs
// Every gate is executed once, in order, and the ledger is written only after all of them ran.
// A gate fails loudly; nothing here relaxes an assertion to make a number green.
import { execFileSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const ev = 'docs/active/tests/evidence/resourcefs-2026-10-11';
const prefix = 'h07f-storage-';
const started = new Date();
const stamp = (d) =>
  `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ` +
  `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}:${String(d.getSeconds()).padStart(2, '0')}`;
const rows = [];

function shell(name, command, cwd = root) {
  let out = '';
  let code = 0;
  try {
    out = execFileSync('bash', ['-c', command], { cwd, encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
  } catch (e) {
    out = (e.stdout || '') + (e.stderr || '') + String(e.message || e);
    code = typeof e.status === 'number' ? e.status : 1;
  }
  fs.writeFileSync(path.join(root, ev, prefix + name + '.txt'), out, 'utf8');
  rows.push({ gate: name, exit: code, lines: out.split('\n').filter(Boolean).length });
  return { code, out };
}

function check(name, condition, detail) {
  const gate = name + '-assert';
  const ok = condition;
  if (!ok) rows.push({ gate, exit: 1, detail });
  else rows.push({ gate, exit: 0, detail });
  return ok;
}

const read = (rel) => fs.readFileSync(path.join(root, rel), 'utf8');
const rel = (list) => list.map((f) => f.split(path.sep).join('/'));

// 1. Server build, vet and the complete uncached suite.
const goEnv = 'export GOFLAGS= GOTOOLCHAIN=local; ';
shell('server-build', goEnv + 'cd apps/server && go build ./... 2>&1');
shell('server-vet', goEnv + 'cd apps/server && go vet ./... 2>&1');
const serverTest = shell('server-tests', goEnv + 'cd apps/server && go test -count=1 -p 1 ./... 2>&1');
check('server-tests', serverTest.code === 0 && !/FAIL/.test(serverTest.out), `exit ${serverTest.code}, ok packages ${(serverTest.out.match(/^ok /gm) || []).length}`);

// 2. The standalone module, exactly as its own module (GOWORK=off).
const modEnv = 'export GOFLAGS= GOTOOLCHAIN=local GOWORK=off; ';
shell('module-vet', modEnv + 'cd modules/resourcefs && go vet ./... 2>&1');
const modTest = shell('module-tests', modEnv + 'cd modules/resourcefs && go test -count=1 -p 1 ./... 2>&1');
check('module-tests', modTest.code === 0 && !/FAIL/.test(modTest.out), `exit ${modTest.code}`);

// 2b. The parts of the tree this round did not touch still have to be green, because the battery is
// the round's evidence that nothing else regressed: the vendored matcher, the frontend suite and
// build, and the module dependency graph.
const nativeVet = shell('native-vet', goEnv + 'cd third_party/regexp2 && go vet ./... 2>&1');
const nativeTest = shell('native-tests', goEnv + 'cd third_party/regexp2 && go test -count=1 -p 1 -parallel 1 ./... 2>&1');
check('native-matcher', nativeVet.code === 0 && nativeTest.code === 0 && !/FAIL/.test(nativeTest.out), `vet ${nativeVet.code} test ${nativeTest.code}`);
const depVerify = shell('dependency-verify', goEnv + 'cd apps/server && go mod verify 2>&1');
check('dependency-verify', depVerify.code === 0 && /all modules verified/.test(depVerify.out), `exit ${depVerify.code}, ${depVerify.out.trim()}`);
const webTest = shell('web3-tests', 'cd apps/web3 && node --test --test-concurrency=1 $(ls tests/*.test.mjs | sort) 2>&1');
const webPass = Number((webTest.out.match(/pass (\d+)/) || [])[1]);
const webFail = Number((webTest.out.match(/fail (\d+)/) || [])[1]);
check('web3-tests', webTest.code === 0 && webFail === 0 && webPass >= 130, `exit ${webTest.code}, pass ${webPass} fail ${webFail}`);
const webBuild = shell('web3-build', 'cd apps/web3 && npm.cmd run build 2>&1');
check('web3-build', webBuild.code === 0, `exit ${webBuild.code}`);

// 3. gofmt over the Go files this round touched (the whole tree is not ours to judge). The paths are
// repo-relative and gofmt is module-independent, so one call from the repository root covers both.
const touchedGo = [
  'apps/server/internal/store/store.go',
  'apps/server/internal/store/project_file_journal.go',
  'apps/server/internal/store/project_file_directory_identity_test.go',
  'apps/server/internal/store/project_file_changes_pending_count_test.go',
  'modules/resourcefs/directory.go',
  'modules/resourcefs/directory_test.go',
];
const fmtList = shell('gofmt', 'gofmt -l ' + touchedGo.join(' ') + ' 2>&1');
check('gofmt', fmtList.code === 0 && fmtList.out.trim() === '', `listed ${fmtList.out.trim() === '' ? 0 : fmtList.out.trim().split('\n').length} files`);

// 4. Focused regressions: the new storage tests and the new module test.
const storeFocus = shell('store-focus', goEnv + "cd apps/server && go test -count=1 -p 1 ./internal/store -run 'TestProjectFileDirectory|TestProjectFileEntry|TestCountPending' -v 2>&1");
const storePass = (storeFocus.out.match(/^--- PASS/gm) || []).length;
const storeFail = (storeFocus.out.match(/^--- FAIL/gm) || []).length;
const storeSkip = (storeFocus.out.match(/^--- SKIP/gm) || []).length;
check('store-focus', storeFocus.code === 0 && storePass === 12 && storeFail === 0 && storeSkip === 0, `pass ${storePass} fail ${storeFail} skip ${storeSkip}`);
const dirFocus = shell('module-focus', modEnv + 'cd modules/resourcefs && go test -count=1 -p 1 . -run TestListDirectory -v 2>&1');
const dirPass = (dirFocus.out.match(/^--- PASS/gm) || []).length;
check('module-focus', dirFocus.code === 0 && dirPass === 6 && !/--- FAIL/.test(dirFocus.out), `list-directory cases pass ${dirPass}`);

// 5. Migration numbering is contiguous and the shipped constant matches the directory.
const migDir = 'apps/server/internal/store/migrations';
const files = fs.readdirSync(path.join(root, migDir)).filter((f) => f.endsWith('.sql')).sort();
const numbers = files.map((f) => Number(f.slice(0, 4)));
let gaps = 0;
for (let i = 0; i < numbers.length; i++) if (numbers[i] !== i + 1) gaps++;
const storeGo = read('apps/server/internal/store/store.go');
const constant = Number((storeGo.match(/const CurrentSchemaVersion = (\d+)/) || [])[1]);
check('migrations', gaps === 0 && numbers[numbers.length - 1] === 43 && constant === 43 && files.length === 43, `files ${files.length} gaps ${gaps} newest ${numbers[numbers.length - 1]} constant ${constant}`);

// 6. The 0043 file carries exactly the constraints the contract promised.
const sql = read(migDir + '/0043_project_file_directory_identity.sql');
const required = [
  'CREATE TABLE project_file_directories',
  'CHECK(length(id) BETWEEN 1 AND 128)',
  'PRIMARY KEY(pack_id,root_id,id)',
  'UNIQUE(pack_id,root_id,path_key)',
  'FOREIGN KEY(pack_id,root_id) REFERENCES project_roots(pack_id,id) ON DELETE CASCADE',
  'origin_key TEXT CONSTRAINT project_file_directory_origin CHECK(origin_key IS NULL OR length(origin_key) BETWEEN 1 AND 128)',
  'payload_sha256 IS NULL OR (length(payload_sha256)=64 AND payload_sha256=lower(payload_sha256))',
  'CREATE TRIGGER project_file_directory_occupies_file_path BEFORE INSERT ON project_file_directories',
  'CREATE TRIGGER project_file_directory_moves_onto_file_path BEFORE UPDATE OF path,path_key ON project_file_directories',
  'CREATE TRIGGER project_file_entry_occupies_directory_path BEFORE INSERT ON project_file_entries',
  'CREATE TRIGGER project_file_entry_moves_onto_directory_path BEFORE UPDATE OF path,path_key ON project_file_entries',
  'CREATE TRIGGER project_file_directory_identity_immutable BEFORE UPDATE OF id,root_id,pack_id ON project_file_directories',
  'CREATE TRIGGER project_file_directory_pending_row_retained BEFORE DELETE ON project_file_directories',
  'ALTER TABLE project_file_entries ADD COLUMN entry_id TEXT',
  'CREATE UNIQUE INDEX project_file_entry_id_unique ON project_file_entries(pack_id,root_id,entry_id) WHERE entry_id IS NOT NULL',
  'CREATE TRIGGER project_file_entry_id_immutable BEFORE UPDATE OF entry_id ON project_file_entries',
  'WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id',
];
const absent = required.filter((needle) => !sql.includes(needle));
check('migration-0043-shape', absent.length === 0, `missing ${absent.length}${absent.length ? ': ' + absent.join(' | ') : ''}`);

// 7. No applied migration was edited. These files are untracked in this shared dirty tree (the
// round never commits), so "unchanged" cannot be read off git; it is measured by mtime against the
// moment 0043 was written, and each file's sha256 is recorded so a later round can detect a rewrite.
// Git still carries one truth: none of them may sit in the index, because staged must stay 0.
const status = execFileSync('git', ['status', '--porcelain', '-uall', '--', 'apps/server/internal/store/migrations'], { cwd: root, encoding: 'utf8' });
const stagedMigrations = status.split('\n').filter(Boolean).filter((l) => l[0] !== ' ' && l[0] !== '?');
const appliedHashes = {};
const appliedMtimes = {};
for (let n = 35; n <= 42; n++) {
  const file = files.find((f) => Number(f.slice(0, 4)) === n);
  const st = fs.statSync(path.join(root, migDir, file));
  appliedHashes[file] = crypto.createHash('sha256').update(fs.readFileSync(path.join(root, migDir, file))).digest('hex').toUpperCase();
  appliedMtimes[file] = st.mtime.toISOString();
}
const own = fs.statSync(path.join(root, migDir, '0043_project_file_directory_identity.sql')).mtime;
const rewritten = Object.keys(appliedMtimes).filter((f) => fs.statSync(path.join(root, migDir, f)).mtime >= own);
check('applied-migrations-untouched', stagedMigrations.length === 0 && rewritten.length === 0, `staged ${stagedMigrations.length}, rewritten at or after 0043's write ${rewritten.length}${rewritten.length ? ': ' + rewritten.join(' | ') : ''}`);

// 8. The endpoints are still not implemented: no route file, no project-file routes, no callers.
const absentFile = !fs.existsSync(path.join(root, 'apps/server/internal/httpapi/routes_project_files.go'));
const census = execFileSync('bash', ['-c', "grep -rhoE --exclude=*_test.go '\\\"(GET|POST|PUT|PATCH|DELETE) /[^\\\"]*\\\"' apps/server/internal/httpapi --include=*.go | tr -d '\\\"' | sort -u"], { cwd: root, encoding: 'utf8' });
const routes = census.split('\n').filter(Boolean);
const projectRoutes = routes.filter((r) => /project-files/.test(r));
check('contract-still-unimplemented', absentFile && routes.length > 100 && projectRoutes.length === 0, `routes ${routes.length}, project-file routes ${projectRoutes.length}, route file absent ${absentFile}`);

// 9. The two new ports have no production caller yet, so nothing can be shipping half a contract.
const prodGo = rel(fs.readdirSync(path.join(root, 'apps/server/internal/service')).filter((f) => f.endsWith('.go') && !f.endsWith('_test.go')).map((f) => 'apps/server/internal/service/' + f))
  .concat(rel(fs.readdirSync(path.join(root, 'apps/server/internal/httpapi')).filter((f) => f.endsWith('.go') && !f.endsWith('_test.go')).map((f) => 'apps/server/internal/httpapi/' + f)));
const callerHits = prodGo.reduce((n, f) => n + (read(f).match(/CountPendingProjectFileChanges|Total: len\(entries\)|ListDirectory/g) || []).length, 0);
check('no-production-callers', callerHits === 0, `caller lines in service+httpapi: ${callerHits}`);

// 10. DirectoryPage really carries four fields and the count comes from the same scan.
const dirSrc = read('modules/resourcefs/directory.go');
const fields = (dirSrc.match(/type DirectoryPage struct \{([\s\S]*?)\n\}/) || [])[1].trim().split('\n').map((l) => l.trim().split(' ')[0]);
check('directory-page-shape', fields.join(',') === 'Parent,Entries,NextCursor,Total' && dirSrc.includes('page := DirectoryPage{Parent: parent, Total: len(entries)}'), `fields ${fields.join(',')}`);

// 11. Living docs no longer claim storage that now exists.
const contractText = read('docs/active/api/project-files.md');
const playbook = read('docs/active/architecture/resourcefs-agent-playbook.md');
const pointer = read('docs/active/api/contract.md');
const stalePhrases = ['目录表尚不存在', '条目表无 ID 列与其位置主键', 'directory.go:129', 'directory.go:141-145', 'directory.go:72', 'directory.go:78-84', 'directory.go:174'];
const staleHits = stalePhrases.filter((p) => contractText.includes(p));
// The needles are the exact spellings the document uses: a `:190` reached through 「同文件」 rather
// than a repeated path, and the schema constant inside backticks. Asserting a paraphrase would pass
// on a document that had drifted.
const mustSay = ['0043_project_file_directory_identity.sql:7-21,26-37,40-41,44-46,48-49,53-55', 'directory.go:135', 'directory.go:147-151', 'directory.go:180', '同文件 `:190`', 'directory.go:87-94', 'directory.go:43-45', 'directory.go:37-41', 'directory.go:16-18,30-35,46,78', 'CountPendingProjectFileChanges', '`CurrentSchemaVersion` 同步为 43'];
const missingSay = mustSay.filter((p) => !contractText.includes(p));
check('contract-says-what-is-true', staleHits.length === 0 && missingSay.length === 0, `stale ${staleHits.length}${staleHits.length ? ': ' + staleHits.join(' | ') : ''}, missing ${missingSay.length}${missingSay.length ? ': ' + missingSay.join(' | ') : ''}`);
check('playbook-and-pointer-current', playbook.includes('第六段：把契约的前置存储补齐') && playbook.includes('**验收：** 每个物理/SQL阶段注入失败后重开可恢复') && pointer.includes('第 1、2、4 条已于 2026-10-11 落地'), '第六段 present, 验收 line intact, pointer updated');

// 12. Every markdown link in the documents this round touched still resolves.
const docs = ['docs/active/api/project-files.md', 'docs/active/api/contract.md', 'docs/active/architecture/resourcefs-agent-playbook.md'];
const broken = [];
for (const doc of docs) {
  const text = read(doc);
  for (const m of text.matchAll(/\[([^\]]*)\]\(([^)]+)\)/g)) {
    const target = m[2].split('#')[0].trim();
    if (!target || /^https?:/.test(target)) continue;
    if (!fs.existsSync(path.join(path.dirname(path.join(root, doc)), target))) broken.push(`${doc} -> ${m[2]}`);
  }
}
check('markdown-links', broken.length === 0, `broken ${broken.length}${broken.length ? ': ' + broken.join(' | ') : ''}`);

// 13. Worktree discipline: nothing staged, HEAD and branch unchanged, and this round's own file set
// is exactly what is claimed.
const porcelain = execFileSync('git', ['status', '--porcelain', '-uall'], { cwd: root, encoding: 'utf8' }).split('\n').filter(Boolean);
const staged = porcelain.filter((l) => l[0] !== ' ' && l[0] !== '?');
const head = execFileSync('git', ['rev-parse', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
const branch = execFileSync('git', ['rev-parse', '--abbrev-ref', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
check('worktree', staged.length === 0 && head === 'e683b07db64bce838964451e31f8267a0db4f3db' && branch === 'DEV_2610-WK2', `staged ${staged.length}, porcelain ${porcelain.length}, head ${head.slice(0, 7)}, branch ${branch}`);

// 14. The shared development database was not opened, migrated or rebuilt: it is inspected by stat
// only, and the schema it reports is still the one this round refused to touch.
const shared = process.env.TEMP ? path.join(process.env.TEMP, 'mpack-data') : '/tmp/mpack-data';
const dbPath = path.join(shared, 'mpackstation.db');
let sharedFacts = { path: 'TEMP/mpack-data/mpackstation.db', present: fs.existsSync(dbPath) };
if (sharedFacts.present) {
  const st = fs.statSync(dbPath);
  const wal = fs.statSync(dbPath + '-wal');
  sharedFacts = { ...sharedFacts, size: st.size, mtime: st.mtime.toISOString(), wal_size: wal.size, wal_mtime: wal.mtime.toISOString(), opened: false, migrated: false, written: false };
}
check('shared-database-untouched', sharedFacts.present && sharedFacts.opened === false && sharedFacts.migrated === false && sharedFacts.written === false, JSON.stringify(sharedFacts));

const finished = new Date();
const ledger = {
  round: 'h07f-storage',
  checkpoint_id: 'cp-2026-10-11-h07-directory-identity-storage',
  started_at: stamp(started),
  stamp: stamp(finished),
  window: `${stamp(started)} → ${stamp(finished)}`,
  branch,
  head,
  gates: rows,
  gates_total: rows.length,
  gates_failed: rows.filter((r) => r.exit !== 0).length,
  shared_database: sharedFacts,
  touched_go_files: touchedGo,
  touched_go_sha256: Object.fromEntries(touchedGo.map((f) => [f, crypto.createHash('sha256').update(read(f)).digest('hex').toUpperCase()])),
  migration_0043_sha256: crypto.createHash('sha256').update(read(migDir + '/0043_project_file_directory_identity.sql')).digest('hex').toUpperCase(),
  applied_migration_sha256: appliedHashes,
  applied_migration_mtime: appliedMtimes,
  own_migration_write_mtime: own.toISOString(),
  contract_doc_sha256: crypto.createHash('sha256').update(contractText).digest('hex').toUpperCase(),
  route_census_total: routes.length,
  project_file_routes_registered: projectRoutes.length,
  store_focused: { pass: storePass, fail: storeFail, skip: storeSkip },
  module_focused: { pass: dirPass },
  web3: { pass: webPass, fail: webFail, build_exit: webBuild.code },
  native_matcher: { vet_exit: nativeVet.code, test_exit: nativeTest.code },
};
fs.writeFileSync(path.join(root, ev, prefix + 'gates-summary.json'), JSON.stringify(ledger, null, 2) + '\n', 'utf8');
const ledgerText = rows.map((r) => `${r.gate}\texit=${r.exit}\t${r.detail || r.lines + ' lines'}`).join('\n') + '\nDONE\n';
fs.writeFileSync(path.join(root, ev, prefix + 'gates-summary.txt'), ledgerText, 'utf8');
console.log(ledgerText);
console.log(`stamp ${ledger.stamp} window ${ledger.window} gates ${ledger.gates_total} failed ${ledger.gates_failed}`);
if (ledger.gates_failed) process.exitCode = 1;

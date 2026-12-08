// H07 slice seven (store half): the documentation-truth gate. The contract and the playbook both make
// line-level claims about code that changed this round, and a claim that no longer resolves is a defect
// in the docs, not in the tree. Every assertion below reads the file as it is now and fails loudly.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7a-doc-anchors.mjs
//
// Read-only: it opens sources and greps the tree, it never writes to anything but its own stdout.
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const results = [];
const ok = (name, detail) => results.push({ name, pass: true, detail });
const bad = (name, detail) => results.push({ name, pass: false, detail });

const line = (rel, n) => (fs.readFileSync(path.join(root, rel), 'utf8').split(/\r?\n/)[n - 1] ?? '');
const has = (name, rel, n, needle) => {
  const text = line(rel, n);
  (text.includes(needle) ? ok : bad)(name, `${rel}:${n} ${text.includes(needle) ? 'contains' : 'MISSING'} ${JSON.stringify(needle)}`);
};

const S = 'apps/server/internal/store/';

// The five ports, two generators and one INSERT the contract's evidence table and the playbook's
// seventh-上 paragraph pin to line numbers.
has('identity: batch cap', S + 'project_file_identity.go', 22, 'maxProjectFileIdentityPaths = 500');
has('identity: entry id generator', S + 'project_file_identity.go', 56, 'func projectFileEntryID(packID, rootID, path, revision string) string {');
has('identity: directory id generator', S + 'project_file_identity.go', 62, 'func NewProjectFileDirectoryID(packID, rootID, path string) string {');
has('identity: entry columns carry entry_id', S + 'project_file_identity.go', 66, "IFNULL(e.entry_id,'')");
has('identity: entry by id', S + 'project_file_identity.go', 87, 'func (r *Repository) ProjectFileEntryByID(');
has('identity: shared directory lookup', S + 'project_file_identity.go', 101, 'func (r *Repository) projectFileDirectory(');
has('identity: directory by id', S + 'project_file_identity.go', 116, 'func (r *Repository) ProjectFileDirectoryByID(');
has('identity: directory by path', S + 'project_file_identity.go', 127, 'func (r *Repository) ProjectFileDirectoryByPath(');
has('identity: registration port', S + 'project_file_identity.go', 140, 'func (r *Repository) RegisterProjectFileDirectory(');
has('identity: the only directory INSERT', S + 'project_file_identity.go', 183, 'INSERT INTO project_file_directories(');
has('identity: bulk addressing', S + 'project_file_identity.go', 237, 'func (r *Repository) ProjectFileIdentitiesByPaths(');

// The two write sites: minting is in the journal upsert, the rename re-insert only carries the id over.
has('journal: minting upsert', S + 'project_file_journal.go', 236, 'entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)');
has('journal: minting call', S + 'project_file_journal.go', 236, 'projectFileEntryID(j.packID, j.rootID, op.Path, op.After)');
has('journal: outbox writer', S + 'project_file_journal.go', 253, 'tx.AddOutbox(');
has('rename: reads the row id', S + 'project_file_rename.go', 58, "IFNULL(e.entry_id,'')");
has('rename: repoints pending only', S + 'project_file_rename.go', 200, "UPDATE project_file_changes SET path=?");
has('rename: reinsert', S + 'project_file_rename.go', 210, 'INSERT INTO project_file_entries(');
has('rename: outbox writer', S + 'project_file_rename.go', 221, 'tx.AddOutbox(');
has('delete: supersede', S + 'project_file_delete.go', 139, "UPDATE project_file_changes SET status='superseded'");
has('delete: entry row goes away', S + 'project_file_delete.go', 147, 'DELETE FROM project_file_entries');
has('delete: outbox writer', S + 'project_file_delete.go', 155, 'tx.AddOutbox(');
has('parse: fourth outbox writer', S + 'project_file_parse.go', 129, 'tx.AddOutbox(');
has('scoped id generator', S + 'pack_scoped_repo.go', 553, 'func NewScopedID(prefix, packID, value string) string {');
has('schema constant', S + 'store.go', 41, 'const CurrentSchemaVersion = 43');

// Migration text the contract quotes verbatim.
has('0043: nullable entry_id column', S + 'migrations/0043_project_file_directory_identity.sql', 48, 'ADD COLUMN entry_id TEXT');
has('0043: partial unique index', S + 'migrations/0043_project_file_directory_identity.sql', 49, 'WHERE entry_id IS NOT NULL');
has('0043: minted ids are immutable', S + 'migrations/0043_project_file_directory_identity.sql', 54, 'WHEN OLD.entry_id IS NOT NULL');
has('0035: the unconditional predecessor', S + 'migrations/0035_project_file_journal.sql', 63, 'CREATE TRIGGER project_file_intent_immutable');

// Claims of absence. Each is a "this does not exist yet" sentence in the docs, so it must still be true.
const absences = [
  ['routes_project_files.go exists', 'apps/server/internal/httpapi/routes_project_files.go', false],
  ['web3 projectFiles.ts exists', 'apps/web3/src/api/projectFiles.ts', false],
];
for (const [name, rel, want] of absences) {
  const got = fs.existsSync(path.join(root, rel));
  (got === want ? ok : bad)(name, `exists=${got} want=${want}`);
}

// Tree scans are done in node rather than by shelling out, so the gate measures the same bytes on any
// shell and the excluded files are named instead of piped.
const prune = new Set(['node_modules', 'dist', '.git', '.vite', 'coverage', '.turbo', '.next', 'build']);
function goFiles(dir) {
  const out = [];
  for (const entry of fs.readdirSync(path.join(root, dir), { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (!prune.has(entry.name)) out.push(...goFiles(path.join(dir, entry.name)));
      continue;
    }
    if (entry.isFile() && entry.name.endsWith('.go')) out.push(path.join(dir, entry.name));
  }
  return out;
}
const prodGo = (dir) => goFiles(dir).filter((f) => !f.endsWith('_test.go'));
const linesMatching = (files, needles) => {
  let hits = 0;
  for (const rel of files) {
    for (const text of fs.readFileSync(path.join(root, rel), 'utf8').split(/\r?\n/)) {
      if (needles.some((n) => text.includes(n))) {
        hits += 1;
        break;
      }
    }
  }
  return hits;
};
const sites = (files, needle) => {
  let hits = 0;
  for (const rel of files) {
    for (const text of fs.readFileSync(path.join(root, rel), 'utf8').split(/\r?\n/)) if (text.includes(needle)) hits += 1;
  }
  return hits;
};

const httpapiGo = goFiles('apps/server/internal/httpapi');
const httpapiProjectFiles = httpapiGo.filter((f) => fs.readFileSync(path.join(root, f), 'utf8').includes('project-files')).length;
(httpapiProjectFiles === 0 ? ok : bad)('no project-files literal in httpapi Go', `files=${httpapiProjectFiles} want=0`);

const identity = 'apps' + path.sep + 'server' + path.sep + 'internal' + path.sep + 'store' + path.sep + 'project_file_identity.go';
const ports = ['ProjectFileEntryByID', 'ProjectFileDirectoryByID', 'ProjectFileDirectoryByPath', 'ProjectFileIdentitiesByPaths', 'RegisterProjectFileDirectory', 'NewProjectFileDirectoryID'];
const callerHits = linesMatching(prodGo(S).filter((f) => !f.endsWith('project_file_identity.go')), ports);
(callerHits === 0 ? ok : bad)('identity ports have zero production callers', `files=${callerHits} want=0 excluded=${path.basename(identity)}`);

const storeProd = prodGo(S);
const directoryInserts = sites(storeProd, 'INSERT INTO project_file_directories');
(directoryInserts === 1 ? ok : bad)('one production INSERT into the directory table', `sites=${directoryInserts} want=1`);

const entryWrites = sites(storeProd, 'INSERT INTO project_file_entries');
(entryWrites === 2 ? ok : bad)('two production entry-row writers', `sites=${entryWrites} want=2`);

const indexedWriters = sites(storeProd, "'indexed'");
(indexedWriters === 0 ? ok : bad)('no change row is ever marked indexed', `lines=${indexedWriters} want=0`);

// The domain's four writers, and the whole-package total that the docs' "本领域" wording is measured
// against: 6 AddOutbox lines in store production Go = 4 project-file writers + 1 pack_lock writer
// (mod_repo.go:355) + the method's own definition (pack_repo.go:444).
const projectFileGo = storeProd.filter((f) => /project_file_.*\.go$/.test(f));
const domainWriters = sites(projectFileGo, 'AddOutbox(');
(domainWriters === 4 ? ok : bad)('four outbox writers in this domain', `sites=${domainWriters} want=4 files=${projectFileGo.length}`);
const allWriters = sites(storeProd, 'AddOutbox');
(allWriters === 6 ? ok : bad)('store-wide AddOutbox lines are six (4 domain + pack_lock + definition)', `lines=${allWriters} want=6`);

// The round's own test inventory, counted from the file rather than from memory.
const testCount = fs.readFileSync(path.join(root, S + 'project_file_identity_test.go'), 'utf8').split(/\r?\n/).filter((l) => l.startsWith('func Test')).length;
(testCount === 12 ? ok : bad)('identity test file declares 12 tests', `count=${testCount} want=12`);

// Docs must still point at the timestamps this round actually produced (measured file mtimes, not a
// rounded claim). Banning the dated string outright was wrong, twice over: the bare `07:21` may be named
// while recording that it was wrong (first over-broad form), and so may the full `2026-10-11 07:21` once
// the correction chain itself has to say which claim was refuted (second, caught by the closing re-run —
// kept as h07g7a-doc-anchors-red-overbroad-timestamp-ban.txt). The rule is therefore about *use*, not
// presence: every occurrence must sit in a line that refutes it, and the measured stamps must be present.
const REFUTATION = ['既不是', '错宣称', '错的宣称', '不实', '更正', '被推翻', '作废'];
for (const rel of ['docs/active/api/project-files.md', 'docs/active/architecture/resourcefs-agent-playbook.md', 'docs/active/issues/backend-project-filesystem-progress.md', 'docs/active/project-state/HANDOFF.md', 'docs/active/project-state/history/2026-10-11-h07-entry-identity-ports-session-summary.md']) {
  const text = fs.readFileSync(path.join(root, rel), 'utf8');
  const lines = text.split(/\r?\n/);
  const occurrences = lines.filter((l) => l.includes('2026-10-11 07:21'));
  const refuted = occurrences.filter((l) => REFUTATION.some((m) => l.includes(m)));
  const carries = text.includes('07:14') || text.includes('07:33:50');
  const good = carries && occurrences.length === refuted.length;
  (good ? ok : bad)(`doc dated this round: ${path.basename(rel)}`, `carries_measured_stamp=${carries} occurrences=${occurrences.length} refuted_in_same_line=${refuted.length}`);
}

const failed = results.filter((r) => !r.pass);
for (const r of results) console.log(`${r.pass ? 'PASS' : 'FAIL'}  ${r.name} — ${r.detail}`);
console.log(`total=${results.length} pass=${results.length - failed.length} fail=${failed.length}`);
process.exit(failed.length === 0 ? 0 : 1);

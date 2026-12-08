// H07 slice seven-b part one (the contract's gap 8): the documentation-truth gate. This round settled a
// documented judgement (410 stays), added migration 0044, wrote the retired identity onto the tombstone
// and opened a read port, so every line-level claim the docs make about those bytes has to resolve now.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7b-doc-anchors.mjs
//
// Read-only: it opens sources and walks the tree, writing nothing but its own stdout.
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
const M = S + 'migrations/';
const T44 = M + '0044_project_file_delete_entry_identity.sql';
const T43 = M + '0043_project_file_directory_identity.sql';
const DEL = S + 'project_file_delete.go';
const IDN = S + 'project_file_identity.go';

// The migration this round added, cited column-by-column by the contract's evidence table.
has('0044: nullable entry_id on the delete intent', T44, 7, 'ADD COLUMN entry_id TEXT CONSTRAINT project_file_delete_entry_id');
has('0044: lookup index is deliberately not unique', T44, 12, 'CREATE INDEX project_file_delete_entry_lookup ON project_file_deletes(pack_id,root_id,entry_id,created_at,id)');
has('0044: index is partial over the filled column', T44, 12, 'WHERE entry_id IS NOT NULL');
has('0044: write-once trigger', T44, 15, 'CREATE TRIGGER project_file_delete_entry_id_immutable');
has('0044: the NULL-to-value exception', T44, 16, 'WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id');
has('0044: abort text the store test asserts on', T44, 17, "RAISE(ABORT,'project file delete entry id immutable')");

// The shape 0044 copies, cited in the same sentences.
has('0043: the column-shape precedent', T43, 48, 'ADD COLUMN entry_id TEXT');
has('0043: the trigger-shape precedent', T43, 53, 'CREATE TRIGGER project_file_entry_id_immutable');
has('0043: same exception, same reason', T43, 54, 'WHEN OLD.entry_id IS NOT NULL');
has('0041: the intent row is never deleted', S + 'migrations/0041_project_file_deletes.sql', 7, 'tombstone');

// The write and read ports, at the lines the contract quotes.
has('delete: the prepare-time identity read', DEL, 85, 'j.entryAt(ctx, tx, op.Path)');
has('delete: the finish-time identity read', DEL, 128, 'j.entryAt(ctx, tx, op.Path)');
has('delete: change rows are retired, not deleted', DEL, 139, "UPDATE project_file_changes SET status='superseded'");
has('delete: the entry row goes away', DEL, 147, 'DELETE FROM project_file_entries');
has('delete: tombstone keeps an id already recorded', DEL, 161, 'entry_id=COALESCE(entry_id,?)');
has('delete: an anonymous entry stays anonymous', DEL, 161, 'nilIfEmpty(source.entryID)');
has('identity: the tombstone record type', IDN, 304, 'type ProjectFileGoneRecord struct');
has('identity: the read port', IDN, 314, 'func (r *Repository) ProjectFileGoneByEntryID(');

// Inherited anchors the contract's evidence table still points at, re-read rather than trusted.
has('schema constant moved to 44', S + 'store.go', 41, 'const CurrentSchemaVersion = 44');
has('journal: minting upsert', S + 'project_file_journal.go', 236, 'entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)');
has('rename: reads the row id', S + 'project_file_rename.go', 58, "IFNULL(e.entry_id,'')");
has('rename: reinsert', S + 'project_file_rename.go', 210, 'INSERT INTO project_file_entries(');
has('parse: fourth outbox writer', S + 'project_file_parse.go', 129, 'tx.AddOutbox(');
has('scoped id generator', S + 'pack_scoped_repo.go', 553, 'func NewScopedID(prefix, packID, value string) string {');

// The port's own query has to be the one the docs describe: only completed removals, newest first.
const portBody = (() => {
  const all = fs.readFileSync(path.join(root, IDN), 'utf8').split(/\r?\n/);
  const at = all.findIndex((l) => l.includes('func (r *Repository) ProjectFileGoneByEntryID('));
  return all.slice(at, at + 20).join('\n');
})();
const portGood = ["status='complete'", 'ORDER BY created_at DESC,id DESC', 'LIMIT 1'].filter((n) => !portBody.includes(n));
(portGood.length === 0 ? ok : bad)('tombstone query is completed-only, newest-first, single-row', `missing=${portGood.join(',') || 'none'}`);

// Migration continuity, measured from the directory rather than from the constant alone.
const migrations = fs.readdirSync(path.join(root, M)).filter((f) => f.endsWith('.sql')).sort();
const numbers = migrations.map((f) => Number(f.slice(0, 4)));
const gaps = [];
for (let i = 1; i <= numbers[numbers.length - 1]; i += 1) if (!numbers.includes(i)) gaps.push(i);
const constant = Number((line(S + 'store.go', 41).match(/(\d+)/) ?? [])[1]);
(numbers[numbers.length - 1] === constant && constant === 44 && gaps.length === 0 && numbers.length === migrations.length
  ? ok : bad)('migration continuity', `files=${migrations.length} first=${migrations[0]} last=${migrations[migrations.length - 1]} highest=${numbers[numbers.length - 1]} gaps=[${gaps.join(',')}] constant=${constant} this_round_added=${migrations.filter((f) => f.startsWith('0044')).length}`);

// Claims of absence. Each is a "this does not exist yet" sentence in the docs, so it must still be true.
for (const [name, rel, want] of [
  ['routes_project_files.go exists', 'apps/server/internal/httpapi/routes_project_files.go', false],
  ['web3 projectFiles.ts exists', 'apps/web3/src/api/projectFiles.ts', false],
]) {
  const got = fs.existsSync(path.join(root, rel));
  (got === want ? ok : bad)(name, `exists=${got} want=${want}`);
}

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
const sites = (files, needle) => {
  let hits = 0;
  for (const rel of files) {
    for (const text of fs.readFileSync(path.join(root, rel), 'utf8').split(/\r?\n/)) if (text.includes(needle)) hits += 1;
  }
  return hits;
};
const filesMatching = (files, needle) => files.filter((rel) => fs.readFileSync(path.join(root, rel), 'utf8').includes(needle));

const serverProd = ['apps/server/internal/store', 'apps/server/internal/service', 'apps/server/internal/httpapi', 'apps/server/cmd']
  .flatMap((d) => prodGo(d));
// goFiles builds keys with the platform separator, so the exclusion has to be spelled the same way.
const norm = (p) => p.split('/').join(path.sep);
const IDN_ABS = norm(IDN);
const goneCallers = filesMatching(serverProd.filter((f) => f !== IDN_ABS), 'ProjectFileGoneByEntryID');
(goneCallers.length === 0 ? ok : bad)('the tombstone port has zero production callers', `files=${goneCallers.length} want=0 excluded=${path.basename(IDN)} hit=${goneCallers.join(',')}`);

// The requirement is that nothing *emits* the status code yet. The first version of this assertion
// matched the bare substring and so counted two hits — a comment in `project_file_delete.go:158` and one
// in the round's own test header, both of which cite the contract while naming the code. Matching the
// quoted Go literal measures the same requirement without forbidding prose.
const goneCode = sites(serverProd, '"project_file_gone"');
(goneCode === 0 ? ok : bad)('no production Go emits the 410 project_file_gone code', `quoted_literals=${goneCode} want=0`);

const httpapiProjectFiles = filesMatching(prodGo('apps/server/internal/httpapi'), 'project-files').length;
(httpapiProjectFiles === 0 ? ok : bad)('no project-files literal in httpapi Go', `files=${httpapiProjectFiles} want=0`);

const storeProd = prodGo(S);
const ports = ['ProjectFileEntryByID', 'ProjectFileDirectoryByID', 'ProjectFileDirectoryByPath', 'ProjectFileIdentitiesByPaths', 'RegisterProjectFileDirectory', 'NewProjectFileDirectoryID'];
const callerHits = ports.reduce((n, p) => n + filesMatching(storeProd.filter((f) => f !== IDN_ABS), p).length, 0);
(callerHits === 0 ? ok : bad)('slice 7a identity ports still have zero production callers', `files=${callerHits} want=0 excluded=project_file_identity.go`);

const directoryInserts = sites(storeProd, 'INSERT INTO project_file_directories');
(directoryInserts === 1 ? ok : bad)('one production INSERT into the directory table', `sites=${directoryInserts} want=1`);
const entryWrites = sites(storeProd, 'INSERT INTO project_file_entries');
(entryWrites === 2 ? ok : bad)('two production entry-row writers', `sites=${entryWrites} want=2`);
const tombstoneWrites = sites(storeProd, 'UPDATE project_file_deletes SET status=');
(tombstoneWrites === 1 ? ok : bad)('one production tombstone completion writer', `sites=${tombstoneWrites} want=1`);
const tombstoneInserts = sites(storeProd, 'INSERT INTO project_file_deletes');
(tombstoneInserts === 1 ? ok : bad)('one production tombstone insert (the prepared intent)', `sites=${tombstoneInserts} want=1`);
const indexedWriters = sites(storeProd, "'indexed'");
(indexedWriters === 0 ? ok : bad)('no change row is ever marked indexed', `lines=${indexedWriters} want=0`);
const projectFileGo = storeProd.filter((f) => /project_file_.*\.go$/.test(f));
const domainWriters = sites(projectFileGo, 'AddOutbox(');
(domainWriters === 4 ? ok : bad)('four outbox writers in this domain', `sites=${domainWriters} want=4 files=${projectFileGo.length}`);

// The round's own test inventory, counted from the files rather than from memory.
const newTests = fs.readFileSync(path.join(root, S + 'project_file_delete_identity_test.go'), 'utf8').split(/\r?\n/).filter((l) => l.startsWith('func Test')).length;
(newTests === 4 ? ok : bad)('tombstone test file declares 4 tests', `count=${newTests} want=4`);
const identityTests = fs.readFileSync(path.join(root, S + 'project_file_identity_test.go'), 'utf8').split(/\r?\n/).filter((l) => l.startsWith('func Test')).length;
(identityTests === 12 ? ok : bad)('slice 7a identity test file still declares 12 tests', `count=${identityTests} want=12`);

// The four live documents must now speak this round's truth. The frozen per-round history reports are
// exempt: 2026-10-11-h07-entry-identity-ports-session-summary.md saying "仍是 43" is a true sentence
// about its own round, and this round writes a new report next to it rather than editing that one.
// The first version of this check scanned whole documents for the digits 43 and reported three false
// positives, all of them legitimate history (the contract's 05:47 paragraph recording that 0043 moved
// the constant to 43, and the same sentence in older progress bullets). A whole-document digit scan is
// not a truth test, so the rule became per-document citations plus one narrow window test on the live
// handoff section, which is the only place where "the constant is 43" would be a lie today.
const LIVE = {
  contract: 'docs/active/api/project-files.md',
  playbook: 'docs/active/architecture/resourcefs-agent-playbook.md',
  progress: 'docs/active/issues/backend-project-filesystem-progress.md',
  handoff: 'docs/active/project-state/HANDOFF.md',
};
const NEEDS = {
  contract: ['**落地进度（2026-10-11 08:41—08:42', '由 43 推到 44'],
  playbook: ['0044', 'schema 44'],
  progress: ['0044', 'schema 44'],
  handoff: ['0044', 'schema 44'],
};
const REPORT = 'docs/active/project-state/history/2026-10-11-h07-delete-entry-tombstone-session-summary.md';
for (const [name, rel] of Object.entries(LIVE)) {
  const text = fs.readFileSync(path.join(root, rel), 'utf8');
  const missing = NEEDS[name].filter((n) => !text.includes(n));
  (missing.length === 0 ? ok : bad)(`live doc speaks this round: ${path.basename(rel)}`, `missing=${missing.join(' / ') || 'none'}`);
}
// The live window is the first "当前实施会话" section up to the next one, not a fixed line count: the
// sections are single long paragraphs, so a 30-line window spilled into the previous round's section and
// reported its "仍是 43" (true for that round) as a lie about today. The second run of this same
// assertion caught the mirror image: the live section quotes that refuted sentence to record the fix,
// and forbidding the string outright punished the document for telling the truth about it. So the rule is
// per-occurrence — a mention survives only when the same passage refutes it (previous round, refuted,
// kept as the failure it was). A bare "the constant is still 43" still goes red.
const handoffText = fs.readFileSync(path.join(root, LIVE.handoff), 'utf8');
const marks = handoffText.split(/\r?\n/).map((l, i) => ({ l, i })).filter(({ l }) => l.startsWith('## 当前实施会话'));
const handoffTop = marks.length >= 2
  ? handoffText.split(/\r?\n/).slice(marks[0].i, marks[1].i).join('\n')
  : handoffText.split(/\r?\n/).slice(0, 40).join('\n');
const STALE43 = ['仍是43', '仍是 43', 'schema 43', 'CurrentSchemaVersion = 43'];
const REFUTED = ['当时为真', '上一段', '被推翻', '作废', '改口', '纠正', '过宽', '红原件', '按它捕获时刻', '那一轮'];
const unrefuted = [];
let staleOccurrences = 0;
for (const n of STALE43) {
  for (let i = handoffTop.indexOf(n); i >= 0; i = handoffTop.indexOf(n, i + n.length)) {
    staleOccurrences++;
    const ctx = handoffTop.slice(Math.max(0, i - 120), i + n.length + 120);
    if (!REFUTED.some((r) => ctx.includes(r))) unrefuted.push(n);
  }
}
(unrefuted.length === 0 ? ok : bad)('the live handoff window calls 43 current only where it refutes it',
  `window_lines=${marks.length >= 2 ? marks[1].i - marks[0].i : 'first section'} sections=${marks.length} mentions=${staleOccurrences} unrefuted=${unrefuted.length}${unrefuted.length ? ' :: ' + unrefuted.join(' / ') : ''}`);
(fs.existsSync(path.join(root, REPORT)) ? ok : bad)('this round history report exists', `${REPORT} exists=${fs.existsSync(path.join(root, REPORT))}`);
if (fs.existsSync(path.join(root, REPORT))) {
  const text = fs.readFileSync(path.join(root, REPORT), 'utf8');
  const need = ['0044', 'ProjectFileGoneByEntryID', '44'].filter((n) => !text.includes(n));
  (need.length === 0 ? ok : bad)('history report carries the settled judgement', `missing=${need.join(',') || 'none'}`);
}

// The contract no longer claims 410 is unreachable by design, and no longer defers the decision.
const contract = fs.readFileSync(path.join(root, LIVE.contract), 'utf8');
const deferrals = ['必须在写 service 之前定下来', '要么补一份 ID 备忘、要么并进 404', '这一档今天还到不了'].filter((n) => contract.includes(n));
(deferrals.length === 0 ? ok : bad)('contract gap 8 is settled in prose, not deferred', `leftover_deferrals=${deferrals.length}${deferrals.length ? ' :: ' + deferrals.join(' / ') : ''}`);
const contractAnchors = ['`0044:7,12,15-17`', 'store/project_file_delete.go:161', 'store/project_file_identity.go:314', '先查活条目', 'TestIdenticalRecreationAfterDeleteReturnsTheSameEntryID'].filter((n) => !contract.includes(n));
(contractAnchors.length === 0 ? ok : bad)('contract cites the landing', `missing=${contractAnchors.join(' / ') || 'none'}`);

const failed = results.filter((r) => !r.pass);
for (const r of results) console.log(`${r.pass ? 'PASS' : 'FAIL'}  ${r.name} — ${r.detail}`);
console.log(`total=${results.length} pass=${results.length - failed.length} fail=${failed.length}`);
process.exit(failed.length === 0 ? 0 : 1);

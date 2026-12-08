// H07 slice seven-b part two (contract precondition 5: the eight service methods): the documentation-truth
// gate. This round put callers on ports that had none, so several sentences in the live documents that were
// true yesterday are false today, and the line numbers the contract cites moved under my own insertions.
// Every check below is evaluated against the current tree; nothing is inherited from an earlier round's run.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7c-doc-anchors.mjs
//
// Read-only: it opens sources and walks the tree, writing nothing but its own stdout.
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const results = [];
const ok = (name, detail) => results.push({ name, pass: true, detail });
const bad = (name, detail) => results.push({ name, pass: false, detail });

const read = (rel) => fs.readFileSync(path.join(root, rel), 'utf8');
const lines = (rel) => read(rel).split(/\r?\n/);
const line = (rel, n) => lines(rel)[n - 1] ?? '';
const has = (name, rel, n, needle) => {
  const text = line(rel, n);
  (text.includes(needle) ? ok : bad)(name, `${rel}:${n} ${text.includes(needle) ? 'contains' : 'MISSING'} ${JSON.stringify(needle)}${text.includes(needle) ? '' : ` actual=${JSON.stringify(text.slice(0, 120))}`}`);
};
const count = (name, rel, needle, want) => {
  const got = lines(rel).filter((l) => l.includes(needle)).length;
  (got === want ? ok : bad)(name, `${path.basename(rel)} ${JSON.stringify(needle)} lines=${got} want=${want}`);
};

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
const relKey = (p) => path.relative(root, p).split(path.sep).join('/');
const prodGo = (dirs) => dirs.flatMap((d) => goFiles(d)).filter((f) => !f.endsWith('_test.go')).map(relKey);

const SVC = 'apps/server/internal/service/project_file_service.go';
const SVCT = 'apps/server/internal/service/project_file_service_test.go';
const S = 'apps/server/internal/store/';
const JRN = S + 'project_file_journal.go';
const IDN = S + 'project_file_identity.go';
const DEL = S + 'project_file_delete.go';
const REN = S + 'project_file_rename.go';
const HTTP = 'apps/server/internal/httpapi/httpapi.go';

// ---------------------------------------------------------------- the eight methods, at the cited lines
for (const [n, sig] of [
  [194, 'func (a *API) ListProjectFiles('],
  [258, 'func (a *API) GetProjectFile('],
  [273, 'func (a *API) ReadProjectFileContent('],
  [309, 'func (a *API) CreateProjectFile('],
  [434, 'func (a *API) SaveProjectFile('],
  [481, 'func (a *API) MoveProjectFile('],
  [569, 'func (a *API) DeleteProjectFile('],
  [620, 'func (a *API) ListProjectFileChanges('],
]) has(`service: contract method at :${n}`, SVC, n, sig);

const publicMethods = lines(SVC).filter((l) => /^func \(a \*API\) [A-Z][A-Za-z]*ProjectFile/.test(l)).length;
(publicMethods === 8 ? ok : bad)('exactly eight public project-file methods', `count=${publicMethods} want=8`);

// The host entry the contract names, and the ordering the 404-vs-410 judgement depends on.
has('service: the binding helper', SVC, 116, 'func (a *API) projectBinding(');
has('service: file access goes through openBoundProject', SVC, 154, 'a.openBoundProject(');
has('service: the ordered judgement reads the live entry first', SVC, 174, 'a.repo.ProjectFileEntryByID(');
has('service: and only then the tombstone', SVC, 181, 'a.repo.ProjectFileGoneByEntryID(');
if (lines(SVC).findIndex((l) => l.includes('a.repo.ProjectFileEntryByID(')) < lines(SVC).findIndex((l) => l.includes('a.repo.ProjectFileGoneByEntryID('))) {
  ok('410 lookup cannot precede the live lookup', 'first live-entry read at :' + (lines(SVC).findIndex((l) => l.includes('a.repo.ProjectFileEntryByID(')) + 1) + ' precedes first tombstone read at :' + (lines(SVC).findIndex((l) => l.includes('a.repo.ProjectFileGoneByEntryID(')) + 1));
} else {
  bad('410 lookup cannot precede the live lookup', 'the tombstone is consulted before the live entry, so a live entry could be reported as gone');
}
has('service: directory creation registers the identity it just minted', SVC, 370, 'b.repo.RegisterProjectFileDirectory(');
has('service: the idempotency credential reads back an existing directory', SVC, 350, 'b.repo.ProjectFileDirectoryByOrigin(');
has('service: 410 is constructed as a DomainError, not a switch case', SVC, 988, 'return &DomainError{Status: 410, Code: "project_file_gone"');

// The 8 new service tests are not the whole focused run: `go test -run ProjectFile` matches every test in
// the package whose name contains ProjectFile, so the ledger's 14 has to equal the 8 new ones plus the 6
// that were already there. Counted from the files, not from memory.
const svcNew = lines(SVCT).filter((l) => l.startsWith('func Test')).length;
const svcAll = goFiles('apps/server/internal/service').flatMap((f) => lines(relKey(f)).filter((l) => /^func Test.*ProjectFile/.test(l))).length;
(svcNew === 8 ? ok : bad)('the new service test file declares 8 contract tests', `count=${svcNew} want=8`);
(svcAll === 14 ? ok : bad)('the service package declares 14 ProjectFile tests in total', `count=${svcAll} want=14 (8 new + 6 pre-existing)`);

// ------------------------------------------------------------- the store anchors the docs cite, re-read
has('journal: the new either-end path guard', JRN, 131, 'func (j *ProjectFileJournal) UnfinishedPathsOn(');
has('journal: the current-revision read', JRN, 143, 'SELECT f.sha256,e.path FROM project_file_entries');
has('journal: the minting upsert', JRN, 251, 'entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)');
has('journal: the change-row insert', JRN, 255, 'INSERT INTO project_file_changes(');
has('journal: the outbox write', JRN, 268, 'tx.AddOutbox(');
has('journal: the record type comment the contract quotes', JRN, 369, 'ProjectFileChangeRecord is a versioned pending input');
has('journal: the sequence reader', JRN, 378, 'func (r *Repository) ListProjectFileChanges(');
has('journal: the sequence reader reports created_at', JRN, 382, 'c.status,c.created_at FROM project_file_changes');
has('journal: the backlog counter comment', JRN, 398, '// CountPendingProjectFileChanges reports how many change rows');
has('journal: the backlog counter', JRN, 406, 'func (r *Repository) CountPendingProjectFileChanges(');
has('journal: the backlog query is pending-only and pack-scoped', JRN, 411, "SELECT count(*) FROM project_file_changes WHERE pack_id=? AND status='pending'");

has('identity: directory-by-origin port', IDN, 209, 'func (r *Repository) ProjectFileDirectoryByOrigin(');
has('identity: batch path lookup', IDN, 249, 'func (r *Repository) ProjectFileIdentitiesByPaths(');
has('identity: the tombstone record type', IDN, 316, 'type ProjectFileGoneRecord struct');
has('identity: the tombstone read port', IDN, 326, 'func (r *Repository) ProjectFileGoneByEntryID(');
has('identity: file id generator mints at first registration', IDN, 56, 'func projectFileEntryID(');
has('identity: directory id generator', IDN, 62, 'func NewProjectFileDirectoryID(');
has('identity: entry-by-id port', IDN, 87, 'func (r *Repository) ProjectFileEntryByID(');
has('identity: directory-by-id port', IDN, 116, 'func (r *Repository) ProjectFileDirectoryByID(');
has('identity: directory-by-path port', IDN, 127, 'func (r *Repository) ProjectFileDirectoryByPath(');
has('identity: the registration port', IDN, 140, 'func (r *Repository) RegisterProjectFileDirectory(');

has('delete: the entry row goes away', DEL, 147, 'DELETE FROM project_file_entries');
has('delete: the tombstone keeps an id already recorded', DEL, 161, 'entry_id=COALESCE(entry_id,?)');
has('rename: reinsert carries the id', REN, 210, 'INSERT INTO project_file_entries(');
has('schema constant is still 44', S + 'store.go', 41, 'const CurrentSchemaVersion = 44');

// This round moved two anchors that the previous round's gate pinned by line number. Recording the drift
// is the honest version of "the old script is left as written": the old numbers now point at other bytes,
// so a reader who runs h07g7b-doc-anchors.mjs today must see it fail rather than guess.
const drift = [['ProjectFileGoneRecord at the 7b-pinned 304', IDN, 304, 'type ProjectFileGoneRecord struct'],
  ['ProjectFileGoneByEntryID at the 7b-pinned 314', IDN, 314, 'func (r *Repository) ProjectFileGoneByEntryID('],
  ['the minting upsert at the 7b-pinned 236', JRN, 236, 'entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)']];
for (const [name, rel, n, needle] of drift) {
  if (!line(rel, n).includes(needle)) {
    ok('previous round anchor is provably stale', `${name} no longer holds its needle; it moved to the line this gate pins above`);
  } else {
    bad('previous round anchor is provably stale', `${name} still matches ${JSON.stringify(needle)} — either the file did not shift or this check is wrong`);
  }
}

// ------------------------------------------------------------------ the transport layer: still absent
for (const [name, rel, want] of [
  ['routes_project_files.go exists', 'apps/server/internal/httpapi/routes_project_files.go', false],
  ['web3 projectFiles.ts exists', 'apps/web3/src/api/projectFiles.ts', false],
]) {
  const got = fs.existsSync(path.join(root, rel));
  (got === want ? ok : bad)(name, `exists=${got} want=${want}`);
}
const routeLines = [];
for (const f of fs.readdirSync(path.join(root, 'apps/server/internal/httpapi'))) {
  if (f.endsWith('.go')) routeLines.push(...lines('apps/server/internal/httpapi/' + f).filter((l) => l.includes('mux.HandleFunc(')));
}
const projectFileRoutes = routeLines.filter((l) => l.includes('project-files')).length;
(projectFileRoutes === 0 ? ok : bad)('no registered route addresses project files', `routes_total=${routeLines.length} project_files_routes=${projectFileRoutes} want=0`);

const httpapi = prodGo(['apps/server/internal/httpapi']);
const httpapiProjectFiles = httpapi.filter((rel) => read(rel).includes('project-files')).length;
(httpapiProjectFiles === 0 ? ok : bad)('no project-files literal in httpapi Go', `files=${httpapiProjectFiles} want=0`);
const httpapiProjectFileSymbols = httpapi.filter((rel) => read(rel).includes('ProjectFile')).length;
(httpapiProjectFileSymbols === 0 ? ok : bad)('no project-file symbol reaches httpapi', `files=${httpapiProjectFileSymbols} want=0`);

// writeHTTPError still routes DomainError first, which is why this round added no switch case.
has('httpapi: DomainError is the first branch', HTTP, 249, 'var de *service.DomainError');
has('httpapi: it is consulted before the sentinel switch', HTTP, 250, 'if errors.As(err, &de)');
if (lines(HTTP).findIndex((l) => l.includes('var de *service.DomainError')) < lines(HTTP).findIndex((l) => /^\tswitch \{$/.test(l))) {
  ok('the switch still comes after the typed branch', `domainerror=:249 switch=:` + (lines(HTTP).findIndex((l) => /^\tswitch \{$/.test(l)) + 1));
} else {
  bad('the switch still comes after the typed branch', 'the typed branch is no longer first, so a new case would be required');
}
const httpapiNewCases = read(HTTP).split(/\r?\n/).filter((l) => l.includes('ErrProjectFile')).length;
(httpapiNewCases === 0 ? ok : bad)('no project-file sentinel added to writeHTTPError', `lines=${httpapiNewCases} want=0`);

// ------------------------------------------------------------------- claims that FLIPPED this round
// "zero callers" was the previous segment's true statement. It is false today, so the gate now measures the
// opposite requirement: each port the service reached has at least one production caller, in this file only.
const ports = ['ProjectFileEntryByID', 'ProjectFileGoneByEntryID', 'RegisterProjectFileDirectory', 'ProjectFileDirectoryByOrigin', 'ProjectFileIdentitiesByPaths'];
const serverProd = prodGo(['apps/server/internal/store', 'apps/server/internal/service', 'apps/server/internal/httpapi', 'apps/server/cmd']);
for (const port of ports) {
  const callers = serverProd.filter((rel) => rel !== IDN && rel !== SVC && read(rel).includes(port));
  const inService = read(SVC).includes(port);
  (callers.length === 0 && inService ? ok : bad)(`port ${port} has exactly one production caller (the service file)`,
    `service_uses=${inService} other_callers=${callers.length}${callers.length ? ' :: ' + callers.join(',') : ''}`);
}
const directoryInserts = serverProd.filter((rel) => read(rel).includes('INSERT INTO project_file_directories')).length;
(directoryInserts === 1 ? ok : bad)('still exactly one production INSERT into the directory table', `sites=${directoryInserts} want=1 (the registration port itself)`);
const indexedWriters = serverProd.filter((rel) => read(rel).includes("'indexed'")).length;
(indexedWriters === 0 ? ok : bad)('no change row is ever marked indexed', `files=${indexedWriters} want=0`);

// 410 moved from "unreachable everywhere" to "reachable in the service layer, unreachable over HTTP".
const goneLiteralService = lines(SVC).filter((l) => l.includes('"project_file_gone"')).length;
const goneLiteralHTTP = httpapi.reduce((n, rel) => n + lines(rel).filter((l) => l.includes('"project_file_gone"')).length, 0);
(goneLiteralService >= 1 && goneLiteralHTTP === 0 ? ok : bad)('410 is constructed in service but emitted by no handler',
  `service_quoted=${goneLiteralService} httpapi_quoted=${goneLiteralHTTP} want=service>=1,http=0`);

// ---------------------------------------------------------------------------- the four live documents
const LIVE = {
  contract: 'docs/active/api/project-files.md',
  playbook: 'docs/active/architecture/resourcefs-agent-playbook.md',
  progress: 'docs/active/issues/backend-project-filesystem-progress.md',
  handoff: 'docs/active/project-state/HANDOFF.md',
};
const REPORT = 'docs/active/project-state/history/2026-10-11-h07-service-project-file-methods-session-summary.md';
const NEEDS = {
  contract: ['前置第 5 条', 'project_file_service.go:170', 'ListProjectFileChanges'],
  playbook: ['project_file_service.go', '八个'],
  progress: ['本轮阶段记录 · 2026-10-11', '八个方法'],
  handoff: ['H07第七段·下之二', '八个方法', '零调用者'],
};
for (const [name, rel] of Object.entries(LIVE)) {
  const text = read(rel);
  const missing = NEEDS[name].filter((n) => !text.includes(n));
  (missing.length === 0 ? ok : bad)(`live doc speaks this round: ${path.basename(rel)}`, `missing=${missing.join(' / ') || 'none'}`);
}
(fs.existsSync(path.join(root, REPORT)) ? ok : bad)('this round history report exists', `${REPORT} exists=${fs.existsSync(path.join(root, REPORT))}`);

// Every citation the live docs make into the five files this round touched has to resolve to a real line,
// and where the doc names a symbol the line has to carry it. This is the check the previous rounds paid
// for: an insertion here shifts a line number there, and a stale citation is a lie about the tree.
const CITED = {
  'project_file_service.go': SVC,
  'project_file_journal.go': JRN,
  'project_file_identity.go': IDN,
  'project_file_delete.go': DEL,
  'project_file_rename.go': REN,
  'store.go': S + 'store.go',
};
const stale = [];
let citations = 0;
for (const rel of Object.values(LIVE)) {
  lines(rel).forEach((text, idx) => {
    const re = /([a-z_0-9]+\.go):(\d+)(?:-(\d+))?/g;
    for (const m of text.matchAll(re)) {
      const file = CITED[m[1]];
      if (!file) continue;
      citations += 1;
      const from = Number(m[2]);
      const to = Number(m[3] || m[2]);
      const total = lines(file).length;
      if (from < 1 || to > total || to < from) stale.push(`${path.basename(rel)}:${idx + 1} ${m[0]} (target has ${total} lines)`);
    }
  });
}
(stale.length === 0 ? ok : bad)('every live-doc citation lands inside its target file', `citations=${citations} out_of_range=${stale.length}${stale.length ? ' :: ' + stale.slice(0, 6).join(' | ') : ''}`);

// The sentence "these ports have zero callers" is now false. It may still appear, but only where the same
// passage refutes it — a document is allowed to quote a superseded claim to record the correction, and a
// gate that forbade the string outright would punish that. Rule inherited from the previous round's red.
const marks = lines(LIVE.handoff).map((l, i) => ({ l, i })).filter(({ l }) => l.startsWith('## 当前实施会话'));
const windowStart = marks.length >= 2 ? marks[0].i : 0;
const windowEnd = marks.length >= 2 ? marks[1].i : 60;
const handoffTop = lines(LIVE.handoff).slice(windowStart, windowEnd).join('\n');
const STALE = ['零调用者', '第5—7条未动', '第 5—7 条未动', '八个端点、service', '八个方法还不存在'];
const REFUTED = ['作废', '被推翻', '纠正', '改口', '上一段', '本段起', '已经', '不再是', '按它捕获时刻', '红原件'];
const unrefuted = [];
let mentions = 0;
for (const n of STALE) {
  for (let i = handoffTop.indexOf(n); i >= 0; i = handoffTop.indexOf(n, n.length + i)) {
    mentions += 1;
    const ctx = handoffTop.slice(Math.max(0, i - 160), i + n.length + 160);
    if (!REFUTED.some((r) => ctx.includes(r))) unrefuted.push(n);
  }
}
(unrefuted.length === 0 ? ok : bad)('the live handoff window asserts a superseded claim only where it refutes it',
  `window_lines=${windowEnd - windowStart} sections=${marks.length} mentions=${mentions} unrefuted=${unrefuted.length}${unrefuted.length ? ' :: ' + unrefuted.join(' / ') : ''}`);

// The contract must no longer defer precondition 5, and must not claim the service layer is missing.
const contract = read(LIVE.contract);
const deferrals = ['八个方法还不存在', '第5—7条未动', 'service 还没有任何项目文件方法', '还没有调用者'].filter((n) => contract.includes(n));
(deferrals.length === 0 ? ok : bad)('contract precondition 5 is recorded as landed, not deferred', `leftover_deferrals=${deferrals.length}${deferrals.length ? ' :: ' + deferrals.join(' / ') : ''}`);
const contractAnchors = ['service/project_file_service.go:170', 'store/project_file_journal.go:131', 'store/project_file_identity.go:209', 'DomainError', 'ListProjectFileChanges'];
const missingAnchors = contractAnchors.filter((n) => !contract.includes(n));
(missingAnchors.length === 0 ? ok : bad)('contract cites where the eight methods landed', `missing=${missingAnchors.join(' / ') || 'none'}`);

// The playbook is the other document that describes the preconditions; its 第5条 line must read as done.
const playbook = read(LIVE.playbook);
const pbMissing = ['project_file_service.go', 'project_file_service_test.go', 'project_file_service_ports_test.go'].filter((n) => !playbook.includes(n));
(pbMissing.length === 0 ? ok : bad)('playbook names the files this round wrote', `missing=${pbMissing.join(', ') || 'none'}`);

// The progress document's top status table is what a reader scans first; it must not still say the ports
// have no caller. Here the check is a plain absence, because that table has no room for a refutation.
const progressTop = lines(LIVE.progress).slice(0, 24).join('\n');
const topStale = ['零调用者', '第5—7条未动'].filter((n) => progressTop.includes(n));
(topStale.length === 0 ? ok : bad)('progress status table speaks current truth', `stale_in_top_table=${topStale.join(' / ') || 'none'}`);

// The fingerprint records this round cites in its documents have to exist and have to be this round's.
const evDir = 'docs/active/tests/evidence/resourcefs-2026-10-11';
for (const f of ['h07g7c-backend-verification.json', 'h07g7c-frontend-verification.json']) {
  const rel = `${evDir}/${f}`;
  if (!fs.existsSync(path.join(root, rel))) { bad(`evidence record ${f}`, 'missing'); continue; }
  const rec = JSON.parse(read(rel));
  const mine = rec.round === 'h07g7c' && Array.isArray(rec.this_round_files);
  (mine ? ok : bad)(`evidence record ${f}`, `round=${rec.round} this_round_files=${rec.this_round_files ? rec.this_round_files.length : 'none'} source_count=${rec.source_count}`);
}
const backendRec = JSON.parse(read(`${evDir}/h07g7c-backend-verification.json`));
const cleanDelta = backendRec.fingerprints.vs_h07g7b;
(cleanDelta.not_declared_by_this_round.length === 0 && cleanDelta.declared_not_in_delta.length === 0 && cleanDelta.added === 3 && cleanDelta.changed === 2
  ? ok : bad)('backend delta against the previous segment is exactly this round\'s five files',
  `added=${cleanDelta.added} changed=${cleanDelta.changed} removed=${cleanDelta.removed} not_declared=${cleanDelta.not_declared_by_this_round.length} declared_not_in_delta=${cleanDelta.declared_not_in_delta.length}`);
(backendRec.fingerprints.vs_h02d.unattributed === 0 ? ok : bad)('every long-range leftover is attributed to a named round',
  `leftovers=${backendRec.fingerprints.vs_h02d.not_declared_by_this_round.length} unattributed=${backendRec.fingerprints.vs_h02d.unattributed}`);

const failed = results.filter((r) => !r.pass);
for (const r of results) console.log(`${r.pass ? 'PASS' : 'FAIL'}  ${r.name} — ${r.detail}`);
console.log(`total=${results.length} pass=${results.length - failed.length} fail=${failed.length}`);
process.exit(failed.length === 0 ? 0 : 1);

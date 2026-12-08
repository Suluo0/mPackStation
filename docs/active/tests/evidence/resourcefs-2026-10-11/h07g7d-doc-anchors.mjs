// H07 slice seven-b part three (contract precondition 6: the eight project-file HTTP endpoints): the
// documentation-truth gate. This round flipped a whole block of measurements the previous round recorded as
// absence — the route file exists now, 8 of the 145 registered routes address project files, and 410 is
// reachable over HTTP — so the checks below measure the presence, and a separate block proves the previous
// round's pins (httpapi.go:249-250, "no route addresses project files") are now stale rather than silently
// editing that script into something that could no longer fail.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7d-doc-anchors.mjs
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
const countLines = (name, rel, needle, want) => {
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

const H = 'apps/server/internal/httpapi/';
const ROUTES = H + 'routes_project_files.go';
const ROUTEST = H + 'routes_project_files_test.go';
const HTTP = H + 'httpapi.go';
const SVC = 'apps/server/internal/service/project_file_service.go';
const S = 'apps/server/internal/store/';
const JRN = S + 'project_file_journal.go';
const IDN = S + 'project_file_identity.go';
const DEL = S + 'project_file_delete.go';
const REN = S + 'project_file_rename.go';

// ----------------------------------------------------------------- the eight endpoints, at the cited lines
has('routes: the registration function', ROUTES, 21, 'func registerProjectFileRoutes(mux *http.ServeMux, app *service.API) {');
for (const [n, needle] of [
  [25, 'mux.HandleFunc("GET /api/packs/{packId}/project-files", func('],
  [38, 'mux.HandleFunc("GET /api/packs/{packId}/project-files/changes", func('],
  [50, 'mux.HandleFunc("GET /api/packs/{packId}/project-files/{entryId}", func('],
  [62, 'mux.HandleFunc("GET /api/packs/{packId}/project-files/{entryId}/content", func('],
  [94, 'mux.HandleFunc("POST /api/packs/{packId}/project-files", func('],
  [128, 'mux.HandleFunc("PUT /api/packs/{packId}/project-files/{entryId}", func('],
  [155, 'mux.HandleFunc("POST /api/packs/{packId}/project-files/{entryId}/move", func('],
  [179, 'mux.HandleFunc("DELETE /api/packs/{packId}/project-files/{entryId}", func('],
]) has(`routes: endpoint at :${n}`, ROUTES, n, needle);

has('routes: the 304 branch is the conditional on the bytes', ROUTES, 82, 'if etag := etagToken(r.Header.Get("If-None-Match"));');
has('routes: and answers 304 with no body', ROUTES, 83, 'w.WriteHeader(http.StatusNotModified)');
has('routes: the delete handler drops the replay flag it is handed', ROUTES, 184, 'if _, err := app.DeleteProjectFile(');
has('routes: the write response embeds the entry and the flag', ROUTES, 196, 'type projectFileWriteResponse struct {');
has('routes: no-store is set in one place', ROUTES, 201, 'func projectFileNoStore(w http.ResponseWriter) {');
has('routes: the ETag writer', ROUTES, 205, 'func setProjectFileETag(w http.ResponseWriter, revision *string) {');
has('routes: the hex fingerprint parser', ROUTES, 215, 'func parseIfMatchFingerprint(r *http.Request) (string, bool) {');
has('routes: the entity-tag unwrapper', ROUTES, 231, 'func etagToken(header string) string {');
has('routes: a missing If-Match is refused, not read as "no precondition"', ROUTES, 242, 'func requireIfMatchFingerprint(w http.ResponseWriter, r *http.Request) (string, bool) {');
has('routes: the base64 body decoder', ROUTES, 254, 'func projectFileContent(w http.ResponseWriter, r *http.Request, encoded *string, required bool) ([]byte, bool) {');
has('routes: an absent or null parent means the bound root', ROUTES, 272, 'func derefDirectoryID(id *string) string {');

countLines('routes: exactly eight endpoints are registered here', ROUTES, 'mux.HandleFunc(', 8);
countLines('routes: no-store is applied to every read', ROUTES, 'projectFileNoStore(w)', 7);
countLines('routes: the no-store literal is written once', ROUTES, '"private, no-store"', 1);
countLines('routes: three write bodies carry reused', ROUTES, 'projectFileWriteResponse{ProjectFileEntry: row, Reused: reused}', 3);
countLines('routes: three writes require an expectation', ROUTES, 'requireIfMatchFingerprint(w, r)', 3);
countLines('routes: two reads parse the fingerprint directly', ROUTES, 'parseIfMatchFingerprint(r)', 2);
countLines('routes: both listings pass "absent" as zero', ROUTES, 'queryLimit(r, "limit", 0)', 2);

// ------------------------------------------------------------------ the registration and the route table
has('httpapi: the single line this round added', HTTP, 120, 'registerProjectFileRoutes(mux, app)');
const routeLines = [];
for (const f of fs.readdirSync(path.join(root, H))) {
  if (f.endsWith('.go') && !f.endsWith('_test.go')) routeLines.push(...lines(H + f).filter((l) => l.includes('mux.HandleFunc(')));
}
const projectFileRoutes = routeLines.filter((l) => l.includes('project-files')).length;
(routeLines.length === 145 && projectFileRoutes === 8 ? ok : bad)('the route table now holds 145 registrations, 8 of them project files',
  `routes_total=${routeLines.length} want=145 project_files_routes=${projectFileRoutes} want=8`);
const httpapi = prodGo(['apps/server/internal/httpapi']);
const literalFiles = httpapi.filter((rel) => read(rel).includes('project-files'));
(literalFiles.length === 1 && literalFiles[0] === ROUTES ? ok : bad)('the project-files literal lives in exactly one production file',
  `files=${literalFiles.length} want=1 :: ${literalFiles.join(',')}`);
// Two production files name a project-file symbol, and the second one is the point of this round: httpapi.go
// grew exactly one line, the registration call. The previous draft of this check wanted one file and so
// reported the registration itself as a leak; what has to hold is that httpapi.go's only occurrence IS that
// line, because anything more would mean the round touched the error switch or the parsers after all.
const symbolFiles = httpapi.filter((rel) => read(rel).includes('ProjectFile'));
const symbolInHTTP = lines(HTTP).map((l, i) => [l, i + 1]).filter(([l]) => l.includes('ProjectFile'));
(symbolFiles.length === 2 && symbolFiles.includes(ROUTES) && symbolFiles.includes(HTTP)
  && symbolInHTTP.length === 1 && symbolInHTTP[0][1] === 120 && symbolInHTTP[0][0].includes('registerProjectFileRoutes(mux, app)')
  ? ok : bad)('the project-file symbol reaches httpapi.go only as the registration line',
  `files=${symbolFiles.length} want=2 :: ${symbolFiles.join(',')} | httpapi_occurrences=${symbolInHTTP.length} want=1 at :${symbolInHTTP.map(([, n]) => n).join(',')}`);

// writeHTTPError was not touched: DomainError is still the first branch, still ahead of the sentinel switch,
// and no project-file sentinel was added to it. This is why 410 became reachable with zero new cases.
has('httpapi: DomainError is the first branch of writeHTTPError', HTTP, 250, 'var de *service.DomainError');
has('httpapi: it is consulted before the sentinel switch', HTTP, 251, 'if errors.As(err, &de) {');
has('httpapi: the sentinel switch still opens after it', HTTP, 260, '\tswitch {');
has('httpapi: the integer parser was left alone', HTTP, 182, 'func parseIfMatch(r *http.Request) (int, bool) {');
has('httpapi: structural refusals reuse the existing 400', HTTP, 320, 'case errors.Is(err, service.ErrInvalidArgument):');
const newCases = lines(HTTP).filter((l) => l.includes('ErrProjectFile')).length;
(newCases === 0 ? ok : bad)('no project-file sentinel case was added to writeHTTPError', `lines=${newCases} want=0`);

// 410 moved from "constructed in service, unreachable over HTTP" to "reachable", and it did so without the
// handler ever naming the code: the literal stays in service, the transport only forwards a DomainError.
has('service: 410 is constructed as a DomainError', SVC, 988, 'return &DomainError{Status: 410, Code: "project_file_gone"');
const goneInHTTP = httpapi.reduce((n, rel) => n + lines(rel).filter((l) => l.includes('"project_file_gone"')).length, 0);
(goneInHTTP === 0 ? ok : bad)('no handler hard-codes the 410 code', `quoted_literals_in_production_httpapi=${goneInHTTP} want=0`);
countLines('the delete test asserts 410 twice', ROUTEST, 'http.StatusGone', 2);
countLines('the delete test names the code both times', ROUTEST, '"project_file_gone"', 2);
countLines('the new test file declares ten contract tests', ROUTEST, 'func Test', 10);

// The eight service methods now have a production caller. The previous round's gate pinned the opposite
// ("exactly one production caller: the service file itself"), so this is the second flip in two rounds and
// the check names both halves: the route file calls all eight, and nothing outside httpapi/service does.
const methods = ['ListProjectFiles', 'GetProjectFile', 'ReadProjectFileContent', 'CreateProjectFile',
  'SaveProjectFile', 'MoveProjectFile', 'DeleteProjectFile', 'ListProjectFileChanges'];
const serverProd = prodGo(['apps/server/internal/store', 'apps/server/internal/service', 'apps/server/internal/httpapi', 'apps/server/cmd']);
const routesText = read(ROUTES);
for (const m of methods) {
  const called = routesText.includes(`app.${m}(`);
  const others = serverProd.filter((rel) => rel !== ROUTES && rel !== SVC && read(rel).includes(`.${m}(`));
  (called && others.length === 0 ? ok : bad)(`service method ${m} is called by the route file and nothing else`,
    `route_file_calls=${called} other_production_callers=${others.length}${others.length ? ' :: ' + others.join(',') : ''}`);
}

// The coverage test once asserted an error code that does not exist anywhere in the tree; the unregistered-
// route probe caught it. What may survive is the sentence that records the mistake, and only as a comment —
// the same rule the document gate applies to a superseded claim. The previous draft of this check had two
// defects of its own: it called walk() once per top-level entry, so the same tree was scanned (and the same
// file reported) several times over, and it counted files where it meant to count occurrences.
const codeDirs = ['apps/server', 'apps/web3/src'];
const invented = [];
{
  const walk = (dir) => {
    for (const e of fs.readdirSync(path.join(root, dir), { withFileTypes: true })) {
      if (e.isDirectory()) { if (!prune.has(e.name)) walk(path.join(dir, e.name)); continue; }
      if (!/\.(go|ts|tsx)$/.test(e.name)) continue;
      const rel = relKey(path.join(root, dir, e.name));
      lines(rel).forEach((text, i) => {
        if (text.includes('route_not_found')) invented.push({ rel, n: i + 1, text });
      });
    }
  };
  for (const d of codeDirs) walk(d);
}
const distinctFiles = [...new Set(invented.map((o) => o.rel))];
const nonComment = invented.filter((o) => !o.text.trim().startsWith('//'));
const unrefutedCode = invented.filter((o) => !o.text.includes('exists nowhere'));
(invented.length === 1 && distinctFiles.length === 1 && distinctFiles[0] === ROUTEST
  && nonComment.length === 0 && unrefutedCode.length === 0
  ? ok : bad)('route_not_found survives only as the comment that refutes it',
  `occurrences=${invented.length} want=1 files=${distinctFiles.length} want=1 (${distinctFiles.join(',')}) non_comment=${nonComment.length} want=0 unrefuted=${unrefutedCode.length} want=0${invented.length ? ' :: ' + invented.map((o) => `${o.rel}:${o.n}`).join(' | ') : ''}`);
has('httpapi: the fallback middleware emits not_found', HTTP, 594, 'func fallbackEnvelopeMiddleware(');

// ------------------------------------------------------------------------- precondition 7 is still absent
(fs.existsSync(path.join(root, 'apps/web3/src/api/projectFiles.ts')) ? bad : ok)('web3 projectFiles.ts is still absent (precondition 7 not landed)',
  `exists=${fs.existsSync(path.join(root, 'apps/web3/src/api/projectFiles.ts'))} want=false`);

// ----------------------------------------------------------- drift: the previous round's pins must now miss
// h07g7c-doc-anchors.mjs is left exactly as written. These four assertions are the honest record of why it
// fails today: the one-line insertion moved the anchors, and the absence it measured became presence.
for (const [name, rel, n, needle] of [
  ['DomainError at the 7c-pinned :249', HTTP, 249, 'var de *service.DomainError'],
  ['errors.As at the 7c-pinned :250', HTTP, 250, 'if errors.As(err, &de) {'],
]) {
  (line(rel, n).includes(needle) ? bad : ok)('previous round anchor is provably stale',
    `${name} ${line(rel, n).includes(needle) ? 'STILL matches — the file did not shift or this check is wrong' : 'no longer holds its needle; it moved by the +1 insertion at :120'}`);
}
has('httpapi: what now sits at the 7c-pinned :249', HTTP, 249, 'func writeHTTPError(');
(fs.existsSync(path.join(root, ROUTES)) ? ok : bad)('the route file the previous round measured as absent now exists', `exists=${fs.existsSync(path.join(root, ROUTES))}`);

// --------------------------------------------------------------------- the five live documents speak
const LIVE = {
  contract: 'docs/active/api/project-files.md',
  playbook: 'docs/active/architecture/resourcefs-agent-playbook.md',
  progress: 'docs/active/issues/backend-project-filesystem-progress.md',
  handoff: 'docs/active/project-state/HANDOFF.md',
  capability: 'docs/active/project-state/capability-status.md',
};
const REPORT = 'docs/active/project-state/history/2026-10-11-h07-httpapi-project-file-endpoints-session-summary.md';
const NEEDS = {
  contract: ['本条已于 2026-10-11 落地', '落地进度（2026-10-11 13:43—14:02，第 6 条）', 'routes_project_files.go'],
  playbook: ['第七段·下之三', 'routes_project_files.go', 'parseIfMatchFingerprint'],
  progress: ['本轮阶段记录 · 2026-10-11 14:35:19', '第七段·下之三', '145条'],
  handoff: ['当前实施会话 · 2026-10-11 14:35:19', 'H07第七段·下之三', 'capability-status.md'],
  capability: ['卡点一', '卡点二', '卡点三', '没有一次真实运行时验证'],
};
for (const [name, rel] of Object.entries(LIVE)) {
  const text = read(rel);
  const missing = NEEDS[name].filter((n) => !text.includes(n));
  (missing.length === 0 ? ok : bad)(`live doc speaks this round: ${path.basename(rel)}`, `missing=${missing.join(' / ') || 'none'}`);
}
(fs.existsSync(path.join(root, REPORT)) ? ok : bad)('this round history report exists', `${REPORT}`);

// The capability snapshot is the handoff document a person reads first, so it must not overstate: it has to
// carry the "no runtime evidence yet" sentence and the schema numbers it blames for that.
const cap = read(LIVE.capability);
for (const [name, needle] of [
  ['capability doc says the evidence is test-level only', '只有**单元/契约测试级**的证据'],
  ['capability doc names the shared database version gap', '共享开发库里是 **39**'],
  ['capability doc names the code tree version', '代码树的数据库结构版本是 **44**'],
  ['capability doc records that no page uses the new read path', '没有任何组件在调用它'],
  ['capability doc records that the eight endpoints have no frontend caller', '八条端点因此没有前端调用者'],
]) (cap.includes(needle) ? ok : bad)(name, `${cap.includes(needle) ? 'present' : 'MISSING'} ${JSON.stringify(needle)}`);

// Every citation the live docs make into the files this round touched has to land inside the target file.
const CITED = {
  'httpapi.go': HTTP,
  'routes_project_files.go': ROUTES,
  'routes_project_files_test.go': ROUTEST,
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

// A superseded claim may still be quoted, but only where the same passage refutes it. Window = the newest
// 当前实施会话 section of the handoff, which is the part a relay reader actually acts on.
const marks = lines(LIVE.handoff).map((l, i) => ({ l, i })).filter(({ l }) => l.startsWith('## 当前实施会话'));
const windowStart = marks.length >= 2 ? marks[0].i : 0;
const windowEnd = marks.length >= 2 ? marks[1].i : 60;
const handoffTop = lines(LIVE.handoff).slice(windowStart, windowEnd).join('\n');
const STALE = ['137条', '都不在树上', '字面量0个文件', '对外仍到不了'];
const REFUTED = ['作废', '从本段起', '上一段', '本段起', '纠正', '改口', '不再', '按它捕获时刻', '红原件'];
const unrefuted = [];
let mentions = 0;
for (const n of STALE) {
  for (let i = handoffTop.indexOf(n); i >= 0; i = handoffTop.indexOf(n, n.length + i)) {
    mentions += 1;
    const ctx = handoffTop.slice(Math.max(0, i - 220), i + n.length + 220);
    if (!REFUTED.some((r) => ctx.includes(r))) unrefuted.push(n);
  }
}
(unrefuted.length === 0 ? ok : bad)('the live handoff window quotes a superseded claim only where it refutes it',
  `window_lines=${windowEnd - windowStart} sections=${marks.length} mentions=${mentions} unrefuted=${unrefuted.length}${unrefuted.length ? ' :: ' + unrefuted.join(' / ') : ''}`);

// The contract must record precondition 6 as landed, and must not still defer it in an unrefuted voice.
const contract = read(LIVE.contract);
const cUnrefuted = [];
let cMentions = 0;
for (const n of ['八个端点在代码里一个都不存在', '第6、7条未动', '第 6、7 条未动', '仍然不存在：137条']) {
  for (let i = contract.indexOf(n); i >= 0; i = contract.indexOf(n, n.length + i)) {
    cMentions += 1;
    const ctx = contract.slice(Math.max(0, i - 400), i + n.length + 400);
    if (!REFUTED.some((r) => ctx.includes(r)) && !ctx.includes('已于 2026-10-11 落地')) cUnrefuted.push(n);
  }
}
(cUnrefuted.length === 0 ? ok : bad)('the contract defers precondition 6 nowhere without refuting it',
  `mentions=${cMentions} unrefuted=${cUnrefuted.length}${cUnrefuted.length ? ' :: ' + cUnrefuted.join(' / ') : ''}`);

// Relative links in the documents this round wrote or edited have to resolve; a handoff doc with a dead
// pointer is worse than none, because it sends the next reader to a file that is not there. One dead pointer
// turned up and it is not this round's: HANDOFF.md:730 is a 2026-10-08 paragraph citing four workbench
// artifacts, three of which are on disk and one of which — go-vet-vcs-assets.txt — has never been on disk
// anywhere under docs/. Inherited citations are left as written (the same rule that keeps
// h07g7b-doc-anchors.mjs failing on purpose), so this check pins the defect by name instead of hiding it:
// exactly one dead link, exactly that one, its three siblings alive, and no file of that name in the tree.
const INHERITED_DEAD = 'docs/active/project-state/HANDOFF.md -> ../tests/evidence/workbench-2026-10-08/go-vet-vcs-assets.txt';
const dead = [];
let linkCount = 0;
for (const rel of [LIVE.capability, LIVE.progress, LIVE.handoff, REPORT]) {
  const dir = path.dirname(rel);
  const re = /\]\(([^)#\s]+)(?:#[^)]*)?\)/g;
  for (const m of read(rel).matchAll(re)) {
    const target = m[1];
    if (/^https?:/.test(target)) continue;
    linkCount += 1;
    if (!fs.existsSync(path.join(root, dir, target))) dead.push(`${rel} -> ${target}`);
  }
}
const siblings = ['go-test-vcs-assets.txt', 'frontend-build-vcs-assets.txt', 'frontend-contracts-vcs-assets.txt']
  .filter((f) => !fs.existsSync(path.join(root, 'docs/active/tests/evidence/workbench-2026-10-08', f)));
let nameAnywhere = 0;
{
  const walk = (dir) => {
    for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
      if (e.isDirectory()) { if (!prune.has(e.name)) walk(path.join(dir, e.name)); continue; }
      if (e.name === 'go-vet-vcs-assets.txt') nameAnywhere += 1;
    }
  };
  walk(path.join(root, 'docs'));
}
(dead.length === 1 && dead[0] === INHERITED_DEAD && siblings.length === 0 && nameAnywhere === 0
  ? ok : bad)('the only dead link in this round\'s documents is the inherited 2026-10-08 one, pinned by name',
  `links=${linkCount} dead=${dead.length} want=1 siblings_missing=${siblings.length} want=0 same_name_in_docs=${nameAnywhere} want=0${dead.length ? ' :: ' + dead.slice(0, 6).join(' | ') : ''}`);
(dead.length === 1 && dead[0] === INHERITED_DEAD ? ok : bad)('no dead link was added by this round',
  `dead_outside_the_pinned_one=${dead.filter((d) => d !== INHERITED_DEAD).length} want=0${dead.filter((d) => d !== INHERITED_DEAD).length ? ' :: ' + dead.filter((d) => d !== INHERITED_DEAD).slice(0, 6).join(' | ') : ''}`);

// A live document that cites HANDOFF.md by absolute line number writes a citation this round invalidates
// itself: every segment inserts a new session section at the top of that file, so every such number moves.
// Three documents did it this round (progress twice, playbook once, HANDOFF citing itself twice) and all five
// were rewritten to content locators. Pinned so the rule cannot be quietly dropped next round.
const byLine = [];
for (const rel of [LIVE.capability, LIVE.progress, LIVE.handoff, LIVE.contract, LIVE.playbook, REPORT]) {
  for (const m of read(rel).matchAll(/(?:HANDOFF\.md|本文件)`?"?」?\s*:(\d+)/g)) byLine.push(`${rel} -> ${m[0].trim()}`);
}
(byLine.length === 0 ? ok : bad)('no live document cites HANDOFF.md by absolute line number',
  `citations=${byLine.length} want=0${byLine.length ? ' :: ' + byLine.slice(0, 6).join(' | ') : ''}`);
// And the locators that replaced them have to name something that is really there.
const locatorChecks = [
  ['the dead-link paragraph names its section', LIVE.handoff, '2026-10-08 那一段的验证条目'],
  ['the progress doc names the same section', LIVE.progress, '2026-10-08那一段的验证条目'],
  ['the error-code entry the untouched citation belongs to', LIVE.handoff, '错误码收敛'],
];
for (const [name, rel, needle] of locatorChecks) {
  const hit = read(rel).includes(needle) || read(rel).includes(needle.replace(/ /g, ''));
  (hit ? ok : bad)(name, `${path.basename(rel)} contains ${JSON.stringify(needle)}=${hit}`);
}

// The fingerprint records this round's documents cite have to exist and be this round's.
const evDir = 'docs/active/tests/evidence/resourcefs-2026-10-11';
for (const f of ['h07g7d-backend-verification.json', 'h07g7d-frontend-verification.json']) {
  const rel = `${evDir}/${f}`;
  if (!fs.existsSync(path.join(root, rel))) { bad(`evidence record ${f}`, 'missing'); continue; }
  const rec = JSON.parse(read(rel));
  (rec.round === 'h07g7d' && Array.isArray(rec.this_round_files) ? ok : bad)(`evidence record ${f}`,
    `round=${rec.round} this_round_files=${rec.this_round_files ? rec.this_round_files.length : 'none'} source_count=${rec.source_count}`);
}
const backendRec = JSON.parse(read(`${evDir}/h07g7d-backend-verification.json`));
const d = backendRec.fingerprints.vs_h07g7c;
(d.not_declared_by_this_round.length === 0 && d.declared_not_in_delta.length === 0 && d.added === 2 && d.changed === 1 && d.removed === 0
  ? ok : bad)('backend delta against the previous segment is exactly this round\'s three files',
  `added=${d.added} changed=${d.changed} removed=${d.removed} not_declared=${d.not_declared_by_this_round.length} declared_not_in_delta=${d.declared_not_in_delta.length}`);
(backendRec.fingerprints.vs_h02d.unattributed === 0 ? ok : bad)('every long-range leftover is attributed to a named round',
  `leftovers=${backendRec.fingerprints.vs_h02d.not_declared_by_this_round.length} unattributed=${backendRec.fingerprints.vs_h02d.unattributed}`);

const failed = results.filter((r) => !r.pass);
for (const r of results) console.log(`${r.pass ? 'PASS' : 'FAIL'}  ${r.name} — ${r.detail}`);
console.log(`total=${results.length} pass=${results.length - failed.length} fail=${failed.length}`);
process.exit(failed.length === 0 ? 0 : 1);

// H07 slice seven-d (contract precondition 6: the eight project-file HTTP endpoints): the command ledger.
// The battery h07g7d-gates.mjs spawns each gate as its own process and each writes its own log ending in a
// lone `exit=N`; this script re-reads those logs from disk and assembles the ledger, so no `detail` below is
// hand-copied. It also does the two things a ledger exists for: (1) every `h07g7d-*.txt` on disk is claimed by
// a row or named in the exclusion list, and (2) the numbers the live documents assert are read back out of the
// logs and compared — a record and its own claims may not disagree.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7d-gates-summary.mjs
//
// Read-only: it writes its own stdout and nothing else.
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const EV = 'docs/active/tests/evidence/resourcefs-2026-10-11';
const results = [];
const ok = (name, detail) => results.push({ name, pass: true, detail });
const bad = (name, detail) => results.push({ name, pass: false, detail });

const read = (f) => fs.readFileSync(path.join(root, EV, f), 'utf8');
const lines = (f) => read(f).split(/\r?\n/);
// The discipline: every log ends with a lone `exit=N`. Anything else means the gate did not finish.
function exitOf(f) {
  const ls = lines(f).map((l) => l.trim()).filter((l) => l !== '');
  const last = ls[ls.length - 1] ?? '';
  const m = /^exit=(-?\d+)$/.exec(last);
  return m ? Number(m[1]) : null;
}
function body(f) {
  const ls = lines(f);
  while (ls.length && ls[ls.length - 1].trim() === '') ls.pop();
  if (/^exit=-?\d+$/.test(ls[ls.length - 1] ?? '')) ls.pop();
  while (ls.length && ls[ls.length - 1].trim() === '') ls.pop();
  return ls;
}
const countOf = (f, re) => body(f).filter((l) => re.test(l)).length;
const countIn = (f, needle) => body(f).reduce((n, l) => n + l.split(needle).length - 1, 0);
const mtime = (f) => fs.statSync(path.join(root, EV, f)).mtime.toISOString().replace('T', ' ').slice(0, 19);

const claimed = new Set();
const ledger = [];
function row(kind, name, file, detail) {
  if (file) claimed.add(file);
  ledger.push({ kind, name, file, detail });
}

// A gate that must exit zero: parse what the log actually says, then require the exit code to agree.
function greenRow(name, file, parse) {
  const ex = exitOf(file);
  const detail = parse(file);
  (ex === 0 ? ok : bad)(`${name} [${file}]`, `${detail} | exit=${ex} want=0 captured_utc=${mtime(file)}`);
  row('gate', name, file, `${detail} | exit=${ex}`);
}
// A preserved failure: the red stays on disk, and the criteria for calling it a legitimate red are re-checked
// here rather than trusted from the round's own narrative.
function redRow(name, file, parse, requireBuildFailed) {
  const ex = exitOf(file);
  const detail = parse(file);
  const buildFailed = !requireBuildFailed || body(file).some((l) => l.includes('[build failed]'));
  const undefinedCount = countIn(file, 'undefined:');
  const harness = body(file).some((l) => /spawnSync|ReferenceError|TypeError|ENOENT/.test(l));
  const legit = ex !== 0 && (!requireBuildFailed || buildFailed) && (!requireBuildFailed || undefinedCount >= 1) && !harness;
  (legit ? ok : bad)(`preserved red: ${name} [${file}]`,
    `${detail} | exit=${ex} want=nonzero build_failed=${buildFailed} undefined_lines=${undefinedCount} harness_error=${harness} captured_utc=${mtime(file)}`);
  row('preserved-failure', name, file, `${detail} | exit=${ex}`);
}
function snapshotRow(name, file) {
  const ex = exitOf(file);
  const b = body(file);
  (ex === 0 ? ok : bad)(`snapshot: ${name} [${file}]`, `${b.join(' ;; ').slice(0, 300)} | exit=${ex} captured_utc=${mtime(file)}`);
  row('snapshot', name, file, b.join(' ;; ').slice(0, 300));
}

// ---------------------------------------------------------------- the battery console, re-read as the index
const console_ = 'h07g7d-battery-console.txt';
const consoleRows = body(console_).filter((l) => l.includes('\t'));
const consoleExit = body(console_).filter((l) => /^unexpected_failures=/.test(l.trim()));
claimed.add(console_);
const expectedNonzero = consoleRows.filter((l) => l.includes('expected=nonzero'));
const zeroRows = consoleRows.filter((l) => !l.includes('expected=nonzero'));
(consoleRows.length === 23 && expectedNonzero.length === 2 && zeroRows.length === 21
  ? ok : bad)('the battery console indexes 23 rows: 2 falsification gates and 21 exit=0 rows',
  `rows=${consoleRows.length} want=23 expected_nonzero=${expectedNonzero.length} want=2 zero=${zeroRows.length} want=21 (18 gates + 3 snapshots)`);
(Number(consoleExit[0]?.split('=')[1]) === 0 ? ok : bad)('the battery itself reported no unexpected failure',
  `${consoleExit[0] ?? 'MISSING'} want=unexpected_failures=0`);
// Every file the console names must exist and must carry the exit code the console claims for it.
const consoleMismatch = [];
for (const l of consoleRows) {
  const [, file, claim] = l.split('\t');
  if (!fs.existsSync(path.join(root, EV, file))) { consoleMismatch.push(`${file} missing`); continue; }
  const ex = exitOf(file);
  const want = claim.includes('expected=nonzero') ? (ex !== 0) : (ex === 0);
  if (!want) consoleMismatch.push(`${file} exit=${ex} console_claims=${claim}`);
}
(consoleMismatch.length === 0 ? ok : bad)('every log the console names exists and agrees with the console about its exit code',
  `checked=${consoleRows.length} mismatches=${consoleMismatch.length}${consoleMismatch.length ? ' :: ' + consoleMismatch.join(' | ') : ''}`);

row('index', 'the battery console that names the 23 spawned gates', console_,
  `rows=${consoleRows.length} expected_nonzero=${expectedNonzero.length} ${consoleExit[0] ?? ''}`);
claimed.add('h07g7d-battery-run-console.txt');
row('index', 'the battery\'s own summary rendering of the same run, written 1ms after the tee\'d console',
  'h07g7d-battery-run-console.txt',
  `rows=${body('h07g7d-battery-run-console.txt').filter((l) => /^(ok|snap) /.test(l)).length} summary="${(body('h07g7d-battery-run-console.txt').find((l) => l.startsWith('battery rows=')) ?? 'MISSING')}" identical_bytes_to_console=${read('h07g7d-battery-run-console.txt') === read(console_)}`);

// The battery's own two renderings describe one run, so they must agree about which 23 gates ran and about
// the numbers it read out of the two red logs. This is the check that catches a battery summarising itself
// generously: the numbers below come from the run console, the truth comes from the logs.
const runConsole = body('h07g7d-battery-run-console.txt');
const consoleFiles = consoleRows.map((l) => l.split('\t')[1]).sort();
const runFiles = runConsole.filter((l) => /^(ok|snap) /.test(l)).map((l) => (l.match(/h07g7d-[a-z0-9-]+\.txt/) ?? [''])[0]).filter(Boolean).sort();
(JSON.stringify(consoleFiles) === JSON.stringify(runFiles) ? ok : bad)('both battery renderings name the same 23 logs',
  `console=${consoleFiles.length} run=${runFiles.length} differ=${consoleFiles.filter((f, i) => f !== runFiles[i]).join(',') || 'none'}`);
const batteryClaims = [
  ['h07g7d-routes-red.txt', /undefined-symbols=(\d+)/, (f) => countIn(f, 'undefined:')],
  ['h07g7d-unregistered-copy.txt', /FAIL=(\d+)/, (f) => countOf(f, /^--- FAIL/)],
];
for (const [file, re, truth] of batteryClaims) {
  const line = runConsole.find((l) => l.includes(file)) ?? '';
  const claimed = Number((line.match(re) ?? [])[1] ?? NaN);
  const actual = truth(file);
  (claimed === actual ? ok : bad)(`the battery's own reading of ${file} matches the log`, `battery_claimed=${claimed} log_says=${actual}`);
}

// ------------------------------------------------------------------------------- the 18 exit=0 command gates
greenRow('httpapi focused regression, the eight endpoints', 'h07g7d-httpapi-focus.txt',
  (f) => `PASS=${countOf(f, /^--- PASS/)} FAIL=${countOf(f, /^--- FAIL/)} SKIP=${countOf(f, /^--- SKIP/)} pkg="${body(f).find((l) => l.startsWith('ok '))?.trim() ?? ''}"`);
greenRow('httpapi full package, no cache', 'h07g7d-httpapi-full.txt', (f) => body(f).find((l) => l.startsWith('ok '))?.trim() ?? 'NO-OK-LINE');
greenRow('store full package, no cache', 'h07g7d-store-full.txt', (f) => body(f).find((l) => l.startsWith('ok '))?.trim() ?? 'NO-OK-LINE');
greenRow('service full package, no cache', 'h07g7d-service-full.txt', (f) => body(f).find((l) => l.startsWith('ok '))?.trim() ?? 'NO-OK-LINE');
greenRow('backend full regression, -p 1', 'h07g7d-backend.txt',
  (f) => `ok_packages=${countOf(f, /^ok /)} fail_lines=${countOf(f, /FAIL/)} want=13/0`);
const emptyBody = (want) => (f) => {
  const b = body(f).filter((l) => l.trim() !== '' && !l.startsWith('go: downloading'));
  return want === 'empty' ? `non_empty_output_lines=${b.length} want=0${b.length ? ' :: ' + b[0].slice(0, 80) : ''}` : `output="${b.join(' ').slice(0, 120)}"`;
};
greenRow('go build ./... (apps/server)', 'h07g7d-server-build.txt', emptyBody('empty'));
greenRow('go vet ./... (apps/server)', 'h07g7d-server-vet.txt', emptyBody('empty'));
greenRow('gofmt -l over this round\'s three Go files', 'h07g7d-gofmt.txt', emptyBody('empty'));
greenRow('resourcefs module tests (GOWORK=off)', 'h07g7d-module-tests.txt', (f) => `ok_packages=${countOf(f, /^ok /)} fail_lines=${countOf(f, /FAIL/)}`);
greenRow('resourcefs module vet (GOWORK=off)', 'h07g7d-module-vet.txt', emptyBody('empty'));
greenRow('go mod verify (apps/server)', 'h07g7d-server-modverify.txt', emptyBody('text'));
greenRow('go mod verify (modules/resourcefs)', 'h07g7d-module-modverify.txt', emptyBody('text'));
greenRow('regexp2 native tests', 'h07g7d-native.txt', (f) => `ok_packages=${countOf(f, /^ok /)} fail_lines=${countOf(f, /FAIL/)}`);
greenRow('regexp2 native vet', 'h07g7d-native-vet.txt', emptyBody('empty'));
greenRow('web3 contract suite', 'h07g7d-web3-suite.txt', (f) => {
  const g = (k) => Number((body(f).find((l) => l.includes(`ℹ ${k} `)) ?? '').split(`ℹ ${k} `)[1]?.split(' ')[0] ?? NaN);
  return `tests=${g('tests')} pass=${g('pass')} fail=${g('fail')} skipped=${g('skipped')}`;
});
greenRow('web3 typecheck (tsc --noEmit)', 'h07g7d-web3-tsc.txt', emptyBody('empty'));
greenRow('web3 build typecheck (tsc -b)', 'h07g7d-web3-tsc-build.txt', emptyBody('empty'));
greenRow('web3 production build (vite build)', 'h07g7d-web3-build.txt', (f) => {
  const b = body(f);
  const mods = b.find((l) => /modules transformed/.test(l)) ?? '';
  const built = b.find((l) => /built in /.test(l)) ?? '';
  return `${mods.trim().slice(0, 60)} / ${built.trim().slice(0, 60)} / lines=${b.length}`;
});
greenRow('documentation-citation repair, run once', 'h07g7d-doc-citation-repair.txt', (f) => {
  const b = body(f);
  const sum = b.find((l) => l.startsWith('citations_shifted=')) ?? 'MISSING';
  return `${sum} edited_docs=${b.filter((l) => /\.md /.test(l)).length}`;
});

// --------------------------------------------------------------------------------------- the three snapshots
snapshotRow('worktree discipline', 'h07g7d-worktree.txt');
snapshotRow('migration continuity', 'h07g7d-migration-continuity.txt');
snapshotRow('shared development database, stat only', 'h07g7d-shared-db-stat.txt');

// ----------------------------------------------------------------- the two falsification gates and the reds
redRow('test-first: delete the whole route file in a temp copy', 'h07g7d-routes-red.txt',
  (f) => `first_undefined="${(body(f).find((l) => l.includes('undefined:')) ?? '').trim().slice(0, 90)}" temp_copy_removed=${body(f).some((l) => l.startsWith('temp copy removed:'))}`, true);
redRow('only the registration line deleted: the tests must fail, not merely fail to build', 'h07g7d-unregistered-copy.txt',
  (f) => `PASS=${countOf(f, /^--- PASS/)} FAIL=${countOf(f, /^--- FAIL/)} not_found_envelopes=${countIn(f, '"code":"not_found"')} temp_copy_removed=${body(f).some((l) => l.startsWith('temp copy removed:'))}`, false);
redRow('the probe that caught the invented route_not_found code', 'h07g7d-routes-unregistered-probe.txt',
  (f) => `PASS=${countOf(f, /^--- PASS/)} FAIL=${countOf(f, /^--- FAIL/)} not_found_envelopes=${countIn(f, '"code":"not_found"')}`, false);
redRow('the original 13:43 red, kept as captured (it cites :167, the file now says :173)', 'h07g7d-httpapi-red.txt',
  (f) => `first_undefined="${(body(f).find((l) => l.includes('undefined:')) ?? '').trim().slice(0, 90)}"`, true);
greenRow('the green that followed that red', 'h07g7d-httpapi-green.txt',
  (f) => `PASS=${countOf(f, /^--- PASS/)} FAIL=${countOf(f, /^--- FAIL/)} pkg="${body(f).find((l) => l.startsWith('ok '))?.trim() ?? ''}"`);

// ----------------------------------------------------------------------------- the documentation-truth gate
greenRow('documentation-truth gate, final run', 'h07g7d-doc-anchors.txt', (f) => {
  const t = body(f).find((l) => l.startsWith('total=')) ?? 'MISSING';
  const [total, pass, fail] = t.split(/\s+/).map((kv) => Number(kv.split('=')[1]));
  return `${t} numbers_read=${[total, pass, fail].every((n) => Number.isFinite(n)) ? 3 : 'NOT-3'} pass_equals_total=${pass === total} fail_is_zero=${fail === 0}`;
});
for (const f of ['h07g7d-doc-anchors-first-attempt.txt', 'h07g7d-doc-anchors-second-attempt.txt']) {
  const t = body(f).find((l) => l.startsWith('total=')) ?? 'MISSING';
  const fail = Number((t.split(/\s+/)[2] ?? 'fail=NaN').split('=')[1]);
  const ex = exitOf(f);
  ((f.endsWith('first-attempt.txt') ? fail === 3 && ex === 1 : fail === 0 && ex === 0) ? ok : bad)(`preserved doc-gate run ${f}`, `${t} exit=${ex} captured_utc=${mtime(f)}`);
  row(f.endsWith('first-attempt.txt') ? 'preserved-failure' : 'preserved-green',
    `doc gate ${f.endsWith('first-attempt.txt') ? 'first attempt (3 red)' : 'third attempt (77 green, superseded by the 81-check final run)'}`, f, `${t} exit=${ex}`);
}

// ------------------------------------------------------- assertions evaluated from records already on disk
for (const f of ['h07g7d-backend-verification.json', 'h07g7d-frontend-verification.json']) {
  claimed.add(f);
  const rec = JSON.parse(read(f));
  const mine = rec.round === 'h07g7d' && rec.passed === true && Array.isArray(rec.this_round_files);
  (mine ? ok : bad)(`fingerprint record ${f}`, `round=${rec.round} passed=${rec.passed} source_count=${rec.source_count} this_round_files=${rec.this_round_files?.length} key_style_backslashes=${String(rec.key_style ?? '').includes('backslashes')}`);
  row('assertion', `fingerprint record ${f}`, f, `round=${rec.round} source_count=${rec.source_count} this_round_files=${rec.this_round_files?.length}`);
}
claimed.add('h07g7d-source-fingerprint-console.txt');
row('snapshot', 'the fingerprint script\'s own console', 'h07g7d-source-fingerprint-console.txt', body('h07g7d-source-fingerprint-console.txt').slice(-1)[0]?.slice(0, 200) ?? '');

// --------------------------------------------- the live documents must not disagree with the logs above
const DOCS = {
  contract: 'docs/active/api/project-files.md',
  playbook: 'docs/active/architecture/resourcefs-agent-playbook.md',
  progress: 'docs/active/issues/backend-project-filesystem-progress.md',
  handoff: 'docs/active/project-state/HANDOFF.md',
  capability: 'docs/active/project-state/capability-status.md',
  report: 'docs/active/project-state/history/2026-10-11-h07-httpapi-project-file-endpoints-session-summary.md',
};
const docText = Object.fromEntries(Object.entries(DOCS).map(([k, rel]) => [k, fs.readFileSync(path.join(root, rel), 'utf8')]));
const allDocs = Object.values(docText).join('\n');
function claim(name, value, expectInDocs = true) {
  const s = String(value);
  const present = allDocs.includes(s);
  (present === expectInDocs ? ok : bad)(name, `value_read_from_log=${s} appears_in_live_docs=${present} want=${expectInDocs}`);
}
// Each number below is read out of a log, never typed in.
claim('the focused regression count the documents cite',
  `${countOf('h07g7d-httpapi-focus.txt', /^--- PASS/)}条**全部PASS／0 FAIL**`);
const unreg = `**9 FAIL／1 PASS**`;
(countOf('h07g7d-unregistered-copy.txt', /^--- FAIL/) === 9 && countOf('h07g7d-unregistered-copy.txt', /^--- PASS/) === 1
  && countIn('h07g7d-unregistered-copy.txt', '"code":"not_found"') === 9 ? ok : bad)('the unregistered copy really is 9 FAIL / 1 PASS / 9 not_found envelopes',
  `FAIL=${countOf('h07g7d-unregistered-copy.txt', /^--- FAIL/)} PASS=${countOf('h07g7d-unregistered-copy.txt', /^--- PASS/)} envelopes=${countIn('h07g7d-unregistered-copy.txt', '"code":"not_found"')}`);
claim('the documents carry that 9/1 pair', unreg);
const g = (f, k) => Number((body(f).find((l) => l.includes(`ℹ ${k} `)) ?? '').split(`ℹ ${k} `)[1]?.split(' ')[0] ?? NaN);
claim('the web3 suite total the documents cite', `${g('h07g7d-web3-suite.txt', 'tests')}/${g('h07g7d-web3-suite.txt', 'pass')}`);
claim('the backend package count the documents cite', `${countOf('h07g7d-backend.txt', /^ok /)}个包ok`);
const docGate = body('h07g7d-doc-anchors.txt').find((l) => l.startsWith('total='));
claim('the final doc-gate count the documents cite', `${docGate.split(/\s+/)[1].split('=')[1]}条0红`);
const wt = Object.fromEntries(body('h07g7d-worktree.txt').map((l) => [l.split('=')[0], l.split('=').slice(1).join('=')]));
claim('the worktree staged count', `staged ${wt.staged}`);
claim('the HEAD the documents cite', String(wt.head).slice(0, 40));
const mig = body('h07g7d-migration-continuity.txt')[0] ?? '';
claim('the migration file count the documents cite', `${mig.match(/migration_files=(\d+)/)?.[1]}个文件`);
claim('the schema constant the documents cite', `仍是${mig.match(/const=(\d+)/)?.[1]}`);
const db = body('h07g7d-shared-db-stat.txt')[0] ?? '';
claim('the shared database size the documents cite', db.match(/size_bytes=(\d+)/)?.[1]);
claim('the shared database mtime the documents cite', db.match(/mtime_utc=([\d\-T:.Z]+)/)?.[1]);
const be = JSON.parse(read('h07g7d-backend-verification.json'));
const fe = JSON.parse(read('h07g7d-frontend-verification.json'));
claim('the backend source count the documents cite', `**${be.source_count}**`);
claim('the frontend source count the documents cite', `**${fe.source_count}**`);
claim('the citation-repair count the documents cite', `${body('h07g7d-doc-citation-repair.txt').find((l) => l.startsWith('citations_shifted='))?.split(' ')[0].split('=')[1]}处`);

// ------------------------------------------------------------------------ self-check: nothing unaccounted for
const EXCLUDED = new Set([
  'h07g7d-battery-console.txt',            // the battery's own index, read above
  'h07g7d-battery-run-console.txt',        // the second battery invocation's console (same rows)
  'h07g7d-source-fingerprint-console.txt', // the fingerprint script's own console
  'h07g7d-gates-summary.txt',              // this script's output
]);
const onDisk = fs.readdirSync(path.join(root, EV)).filter((f) => f.startsWith('h07g7d-') && f.endsWith('.txt'));
const unaccounted = onDisk.filter((f) => !claimed.has(f) && !EXCLUDED.has(f));
(unaccounted.length === 0 ? ok : bad)('every h07g7d-*.txt on disk is claimed by a ledger row or named in the exclusion list',
  `on_disk=${onDisk.length} claimed=${[...claimed].filter((f) => f.endsWith('.txt')).length} excluded=${EXCLUDED.size} unaccounted=${unaccounted.length}${unaccounted.length ? ' :: ' + unaccounted.join(' | ') : ''}`);
const claimedMissing = [...claimed].filter((f) => !fs.existsSync(path.join(root, EV, f)));
(claimedMissing.length === 0 ? ok : bad)('every file this ledger claims actually exists', `missing=${claimedMissing.length}${claimedMissing.length ? ' :: ' + claimedMissing.join(' | ') : ''}`);
const noExit = onDisk.filter((f) => exitOf(f) === null && !EXCLUDED.has(f));
(noExit.length === 0 ? ok : bad)('every claimed log ends with a lone exit=N', `offenders=${noExit.length}${noExit.length ? ' :: ' + noExit.join(' | ') : ''}`);

// --------------------------------------------------------------------------------------------- the ledger
const out = [];
out.push(`# h07g7d command ledger, assembled by h07g7d-gates-summary.mjs at ${new Date().toISOString()}`);
out.push(`# every detail below is parsed out of the named log; nothing is hand-copied`);
out.push(`# rows=${ledger.length} index=${ledger.filter((r) => r.kind === 'index').length} gate=${ledger.filter((r) => r.kind === 'gate').length} snapshot=${ledger.filter((r) => r.kind === 'snapshot').length} preserved_failure=${ledger.filter((r) => r.kind === 'preserved-failure').length} preserved_green=${ledger.filter((r) => r.kind === 'preserved-green').length} assertion=${ledger.filter((r) => r.kind === 'assertion').length}`);
for (const r of ledger) out.push(`${r.kind}\t${r.name}\t${r.file ?? '-'}\t${r.detail}`);
const fails = results.filter((r) => !r.pass);
out.push('');
for (const r of results) out.push(`${r.pass ? 'PASS' : 'FAIL'}  ${r.name} — ${r.detail}`);
out.push(`total=${results.length} pass=${results.length - fails.length} fail=${fails.length}`);
console.log(out.join('\n'));
process.exit(fails.length === 0 ? 0 : 1);

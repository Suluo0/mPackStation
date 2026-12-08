// H07 slice seven (contract 前置第 5 条 · service eight methods): the gate ledger.
//
// The ledger is re-derived from the logs already on disk rather than retyped: a row that cannot be
// re-derived from a file is a row that does not belong here. Every `detail` below is parsed, and every
// `captured` is that log's own mtime, so the round's timings come from the filesystem rather than from
// the console a battery happens to print. Read-only apart from its own two output files.
//
//   cd /d/workIn/mPackStation && node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7c-gates-summary.mjs
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const ev = 'docs/active/tests/evidence/resourcefs-2026-10-11';
const hk = (ms) => new Date(ms + 8 * 3600e3).toISOString().slice(0, 19).replace('T', ' ');
const capture = (name) => hk(fs.statSync(path.join(root, ev, name)).mtimeMs);
const read = (name) => fs.readFileSync(path.join(root, ev, name), 'utf8').replace(/\r/g, '');
const lines = (name) => read(name).split('\n').filter((l) => l !== '');
const exitOf = (name) => {
  // The marker a run appends sits alone on its last line. Reading the *first* `exit=` in a file takes a
  // quoted sentence inside some other tool's output as this run's status, so the last one wins.
  const all = [...read(name).matchAll(/^exit=(-?\d+)[ \t]*$/gm)];
  return all.length ? Number(all[all.length - 1][1]) : null;
};
const count = (name, re) => lines(name).filter((l) => re.test(l)).length;
const first = (name, re) => (read(name).match(re) ?? [])[1];
const blank = (name) => lines(name).filter((l) => !l.startsWith('exit=')).length;
const slowest = (name, n) => lines(name).filter((l) => l.startsWith('ok'))
  .map((l) => l.split('\t').pop()).sort((a, b) => parseFloat(b) - parseFloat(a)).slice(0, n).join(',');

const rows = [];
const row = (name, kind, log, detail, extra = {}) =>
  rows.push({ name, kind, log, exit: log ? exitOf(log) : null, captured: log ? capture(log) : null, detail, ...extra });

// ------------------------------------------------------------------ the twenty pass/fail command gates
row('store focused regression (5 service-support port cases)', 'command', 'h07g7c-store-focus.txt',
  `--- PASS=${count('h07g7c-store-focus.txt', /^--- PASS/)} FAIL=${count('h07g7c-store-focus.txt', /^--- FAIL/)} SKIP=${count('h07g7c-store-focus.txt', /^--- SKIP/)} ok_line=${lines('h07g7c-store-focus.txt').find((l) => l.startsWith('ok'))}`);
row('store full-package regression, no cache', 'command', 'h07g7c-store-full.txt',
  lines('h07g7c-store-full.txt').find((l) => l.startsWith('ok')));
row('service focused regression (-run ProjectFile, whole family)', 'command', 'h07g7c-service-focus.txt',
  `--- PASS=${count('h07g7c-service-focus.txt', /^--- PASS/)} FAIL=${count('h07g7c-service-focus.txt', /^--- FAIL/)} SKIP=${count('h07g7c-service-focus.txt', /^--- SKIP/)} new_contract_cases=${['TestListProjectFilesIsOneBoundedLevelWithStoredIdentities', 'TestProjectFileMetadataAndBytesAddressOneEntry', 'TestCreateProjectFileEntryShapes', 'TestSaveProjectFileReplacesBytesAndJudgesEveryConflict', 'TestMoveProjectFileCarriesIdentityAndSeparatesItsConflicts', 'TestDeleteProjectFileRemovesBytesAndRetiresTheIdentity', 'TestListProjectFileChangesPollsTheSequenceAndCountsBacklog', 'TestProjectFileFailureTableNamesEveryDocumentedRow'].filter((n) => read('h07g7c-service-focus.txt').includes(n)).length} ok_line=${lines('h07g7c-service-focus.txt').find((l) => l.startsWith('ok'))}`);
row('service full-package regression, no cache', 'command', 'h07g7c-service-full.txt',
  lines('h07g7c-service-full.txt').find((l) => l.startsWith('ok')));
row('httpapi full-package regression, no cache', 'command', 'h07g7c-httpapi-full.txt',
  lines('h07g7c-httpapi-full.txt').find((l) => l.startsWith('ok')) + ' — nothing was added to this package, so the row is a non-regression check on the transport layer the eight methods do not yet reach');
row('backend full regression, no cache (-p 1)', 'command', 'h07g7c-backend.txt',
  `ok_packages=${count('h07g7c-backend.txt', /^ok/)} no_test_files=${count('h07g7c-backend.txt', /no test files/)} FAIL=${count('h07g7c-backend.txt', /^FAIL/)} slowest=${slowest('h07g7c-backend.txt', 3)}`);
row('go build ./... (apps/server)', 'command', 'h07g7c-server-build.txt', `output_lines=${blank('h07g7c-server-build.txt')}`);
row('go vet ./... (apps/server)', 'command', 'h07g7c-server-vet.txt', `output_lines=${blank('h07g7c-server-vet.txt')}`);
row('gofmt -l over the five Go files this round touched', 'command', 'h07g7c-gofmt.txt', `output_lines=${blank('h07g7c-gofmt.txt')}`);
row('resourcefs module tests (GOWORK=off)', 'command', 'h07g7c-module-tests.txt', `ok_packages=${count('h07g7c-module-tests.txt', /^ok/)}`);
row('resourcefs module vet (GOWORK=off)', 'command', 'h07g7c-module-vet.txt', `output_lines=${blank('h07g7c-module-vet.txt')}`);
row('go mod verify (apps/server)', 'command', 'h07g7c-server-modverify.txt', lines('h07g7c-server-modverify.txt')[0]);
row('go mod verify (modules/resourcefs)', 'command', 'h07g7c-module-modverify.txt', lines('h07g7c-module-modverify.txt')[0]);
row('regexp2 native tests', 'command', 'h07g7c-native.txt',
  `ok_packages=${count('h07g7c-native.txt', /^ok/)} no_test_files=${count('h07g7c-native.txt', /no test files/)}`);
row('regexp2 native vet', 'command', 'h07g7c-native-vet.txt', `output_lines=${blank('h07g7c-native-vet.txt')}`);
row('web3 contract suite (node --test, explicit file list)', 'command', 'h07g7c-web3-suite.txt',
  `tests=${first('h07g7c-web3-suite.txt', /ℹ tests (\d+)/)} pass=${first('h07g7c-web3-suite.txt', /ℹ pass (\d+)/)} fail=${first('h07g7c-web3-suite.txt', /ℹ fail (\d+)/)} — this round wrote no frontend file, so the suite is whole-project discipline, not evidence for the eight methods`);
row('web3 typecheck (tsc --noEmit)', 'command', 'h07g7c-web3-tsc.txt', `output_lines=${blank('h07g7c-web3-tsc.txt')}`);
row('web3 build typecheck (tsc -b)', 'command', 'h07g7c-web3-tsc-build.txt',
  `output_lines=${blank('h07g7c-web3-tsc-build.txt')} — the two web3 typecheck rows are the two programs of the package's own \`tsc -b && vite build\` script, spawned directly through node because a .cmd shim cannot be spawned without a shell on Windows`);
row('web3 production build (vite build)', 'command', 'h07g7c-web3-build.txt',
  `built_in=${first('h07g7c-web3-build.txt', /built in ([\d.]+)s/)}s modules=${first('h07g7c-web3-build.txt', /(\d+) modules transformed/)}`);
row('documentation-truth gate (code anchors, caller claims, live-doc citations)', 'command', 'h07g7c-doc-anchors.txt',
  lines('h07g7c-doc-anchors.txt').find((l) => l.startsWith('total=')) + ' — outside the battery on purpose: it reads the document chain, which was still being written while the battery ran');

// ------------------------------------------------------------------ the three snapshot rows
row('worktree discipline snapshot', 'snapshot', 'h07g7c-worktree.txt', lines('h07g7c-worktree.txt').join(' | '));
row('migration continuity snapshot (44 files, no gaps, constant 44, 0 added this round)', 'snapshot',
  'h07g7c-migration-continuity.txt',
  lines('h07g7c-migration-continuity.txt').join(' | ') + ' — captured 10:45:25, after the parser fix; the defective first version is kept as a preserved row below');
row('shared development database, stat only', 'snapshot', 'h07g7c-shared-db-stat.txt',
  lines('h07g7c-shared-db-stat.txt').join(' | '));

// ------------------------------------------------------------------ the four preserved failures
row('test-first red, reproduced in a temp copy of the tree', 'preserved', 'h07g7c-service-red.txt',
  `undefined_lines=${count('h07g7c-service-red.txt', /undefined/)} undefined_colon=${count('h07g7c-service-red.txt', /undefined:/)} build_failed=${/\[build failed\]/.test(read('h07g7c-service-red.txt'))} first_line=${lines('h07g7c-service-red.txt').find((l) => l.includes('undefined:'))} — the eight contract cases were compiled against a copy of the repository with project_file_service.go removed, so this is the red the green above answers; the repository itself was never modified and the temp copy is deleted (last line of the log)`);
row('migration continuity snapshot, defective first parser, kept', 'preserved',
  'h07g7c-migration-continuity-defective-first-parser.txt',
  lines('h07g7c-migration-continuity-defective-first-parser.txt').join(' | ') + ' — exit=0 with a wrong value: the first parser matched the doc-comment line above the constant, so `replace(/\\D/g,\'\')` returned the empty string and the row reported `const=` with no number. An exit code alone does not make a snapshot true; the parser now requires `^const CurrentSchemaVersion = \\d+$` and throws if no line matches');
row('documentation gate red: an anchor of its own was wrong, kept', 'preserved',
  'h07g7c-doc-anchors-red-wrong-anchor-and-docs-not-synced.txt',
  lines('h07g7c-doc-anchors-red-wrong-anchor-and-docs-not-synced.txt').find((l) => l.startsWith('total=')) + ' — 5 failures on the first run: one was the gate pinning \`CountPendingProjectFileChanges\`\'s SELECT to :406 where that line is the func signature (the query is at :411), the other four were the four live documents not yet synced. The anchor was the check being wrong, so the check moved; the four doc failures were the docs being wrong, so the docs moved');
row('documentation gate red: docs not yet synced, kept', 'preserved', 'h07g7c-doc-anchors-red-docs-not-synced.txt',
  lines('h07g7c-doc-anchors-red-docs-not-synced.txt').find((l) => l.startsWith('total=')) + ' — 4 failures, all four being the live documents still silent about this round plus the history report not existing yet; the gate said the true thing and the documents were the thing to fix');

// ------------------------------------------------------------------ three rows derived from records
const backendRec = JSON.parse(read('h07g7c-backend-verification.json'));
const frontendRec = JSON.parse(read('h07g7c-frontend-verification.json'));
row('backend source fingerprint vs the previous segment (h07g7b)', 'assertions', null,
  `now=${backendRec.fingerprints.vs_h07g7b.now_count} baseline=${backendRec.fingerprints.vs_h07g7b.baseline_count} added=${backendRec.fingerprints.vs_h07g7b.added} changed=${backendRec.fingerprints.vs_h07g7b.changed} removed=${backendRec.fingerprints.vs_h07g7b.removed} unchanged=${backendRec.fingerprints.vs_h07g7b.unchanged} not_declared=${backendRec.fingerprints.vs_h07g7b.not_declared_by_this_round.length} declared_not_in_delta=${backendRec.fingerprints.vs_h07g7b.declared_not_in_delta.length}`,
  { derived_from: 'h07g7c-backend-verification.json' });
row('backend source fingerprint vs the long-range baseline (h02d-icon-bytes)', 'assertions', null,
  `now=${backendRec.fingerprints.vs_h02d.now_count} baseline=${backendRec.fingerprints.vs_h02d.baseline_count} added=${backendRec.fingerprints.vs_h02d.added} changed=${backendRec.fingerprints.vs_h02d.changed} unchanged=${backendRec.fingerprints.vs_h02d.unchanged} leftovers=${backendRec.fingerprints.vs_h02d.not_declared_by_this_round.length} attributed_to_named_rounds=${backendRec.fingerprints.vs_h02d.leftover_attribution.length} unattributed=${backendRec.fingerprints.vs_h02d.unattributed}`,
  { derived_from: 'h07g7c-backend-verification.json' });
row('frontend source fingerprint vs both baselines', 'assertions', null,
  `now=${frontendRec.fingerprints.vs_h07g7b.now_count} vs_h07g7b changed=${frontendRec.fingerprints.vs_h07g7b.changed} added=${frontendRec.fingerprints.vs_h07g7b.added} removed=${frontendRec.fingerprints.vs_h07g7b.removed} vs_h02d_changed=${frontendRec.fingerprints.vs_h02d.changed} added=${frontendRec.fingerprints.vs_h02d.added} removed=${frontendRec.fingerprints.vs_h02d.removed}`,
  { derived_from: 'h07g7c-frontend-verification.json' });

// ------------------------------------------------------------------ self-check: no log left unaccounted
const commands = rows.filter((r) => r.kind === 'command');
const snapshots = rows.filter((r) => r.kind === 'snapshot');
const preserved = rows.filter((r) => r.kind === 'preserved');
const assertions = rows.filter((r) => r.kind === 'assertions');
const failedGates = commands.filter((r) => r.exit !== 0);

const EXTRA_LOGS = [
  'h07g7c-battery-console.txt (the battery script writing its own table of results; the per-command logs it names are the rows above)',
  'h07g7c-battery-run-console.txt (the same battery run captured from the shell, including the per-command timings)',
  'h07g7c-source-fingerprint-console.txt (the fingerprint recorder speaking about its own run; its two JSON records are the derived rows above)',
  'h07g7c-doc-citation-repair.txt (the citation repair pass: 12 keys, 29 line replacements across three live documents — a document-editing tool, not a gate)',
  'h07g7c-doc-claim-repair.txt (the claim repair pass: 5 statements in the contract that this round made false — likewise a tool, not a gate)',
];
// Files this script and the closing verifier write *after* a run begins. The first version of this
// self-check exempted none of them, so re-running the assembler reported its own ledger as an unaccounted
// log and exited 1 (kept as h07g7c-gates-summary-selfcheck-caught-own-output.txt). A check that makes its
// own script unrunnable twice is a defect in the check, so these are declared here by name instead.
const NON_ROW_OUTPUTS = [
  'h07g7c-gates-summary.txt (this script\'s own ledger output)',
  'h07g7c-gates-summary-selfcheck-caught-own-output.txt (the shell capture of the rerun that proved the defect above; it names itself, which is exactly why a self-referential check has to list it)',
  'h07g7c-doc-anchors-inside-close.txt (the documentation gate re-executed by the closing verifier, after this ledger was written)',
  'h07g7c-close-console.txt (the closing verifier speaking about its own run)',
  'h07g7c-close-first-attempt-refused.txt (the same verifier refusing to write state.json on its first pass: six assertions, all six wrong in the script rather than in the round; kept because a refusal that produced no write is the evidence that the gate has teeth)',
  'h07g7c-post-close-addendum-console.txt (the addendum that re-measures the tree against files the close itself wrote)',
  'h07g7c-doc-anchors-after-addendum.txt (the documentation gate executed once more after the addendum and after the documents were edited to register its three own-pass defects; kept under its own name rather than over h07g7c-doc-anchors.txt so the log the addendum read stays the log it read)',
];
const declared = [...EXTRA_LOGS, ...NON_ROW_OUTPUTS];
const claimed = new Set(rows.filter((r) => r.log).map((r) => r.log));
const onDisk = fs.readdirSync(path.join(root, ev)).filter((f) => f.startsWith('h07g7c-') && f.endsWith('.txt')).sort();
const unaccounted = onDisk.filter((f) => !claimed.has(f) && !declared.some((e) => e.startsWith(`${f} `)));
if (unaccounted.length) {
  console.error(`unaccounted log files: ${unaccounted.join(', ')}`);
  process.exit(1);
}

const captured = rows.filter((r) => r.captured).map((r) => r.captured).sort();
const batteryRows = captured.filter((t) => t <= '2026-10-11 10:43:51');
const batteryWindow = `${batteryRows[0]} -> ${batteryRows[batteryRows.length - 1]}`;

// The code landing times are read from the five files' own mtimes rather than retyped from memory, in
// mtime order, with the role each file played in the test-first sequence called out separately.
const landed = backendRec.this_round_files
  .map((f) => `${hk(fs.statSync(path.join(root, f)).mtimeMs)} ${path.basename(f)}`)
  .sort();

const summary = {
  round: 'h07g7c',
  scope: 'H07 slice seven (contract 前置第 5 条): eight service methods behind openBoundProject, the resourcefs/store sentinels translated into *service.DomainError, four store facts and two store ports added for them; preconditions 6 and 7 untouched',
  code_landing: `${landed.join(' / ')} (file mtimes). Order as measured: the service test predates the service implementation by 35s, which is the sequence the reproduced red below proves; on the store side project_file_journal.go (09:48:49) predates project_file_service_ports_test.go (09:50:53) while project_file_identity.go (09:51:03) follows it, so the store additions are proven only by their green focused run — this round keeps no store-side red log and does not claim one`,
  progress_entry_stamp: '2026-10-11 11:25:05 (a clock read one second before the document chain was written; the documents\' real mtimes are measured by the closing verifier)',
  log_capture_window: `${captured[0]} -> ${captured[captured.length - 1]}`,
  battery_window: `${batteryWindow} (22 of the battery\'s 23 rows; the twenty-third is the migration snapshot, rewritten at 10:45:25 after its parser was fixed)`,
  timezone: 'Asia/Hong_Kong',
  execution: 'the command gates ran inside one battery script (h07g7c-gates.mjs), but the battery spawns each gate as its own command and gives each its own log ending in a lone exit=N line, so every command row here is parsed from a separate file rather than read out of one combined transcript; the battery itself prints per-command timings and exits non-zero on any unexpected failure (unexpected_failures=0 on disk). The documentation-truth gate deliberately sits outside the battery, because it reads the document chain that was still being written while the battery ran',
  documentation_gate_runs: 'the documentation gate ran three times and all three logs are on disk: the 78-assertion red kept as h07g7c-doc-anchors-red-wrong-anchor-and-docs-not-synced.txt (5 failures, one of them the gate\'s own wrong anchor), the 79-assertion red kept as h07g7c-doc-anchors-red-docs-not-synced.txt (4 failures, all of them unsynced documents), and the final green h07g7c-doc-anchors.txt (79/79). The battery run before those has no separate log because the doc gate is not in the battery',
  battery_crash_runs: 'the battery itself crashed twice before it ran through: once on ReferenceError: spawnSync is not defined (node --check parses a file, it does not prove the identifiers in it resolve), and once reporting its own crash (exit=-1, undefined-symbols=0) as the expected test-first red, after which the red judgement was tightened to require [build failed] plus at least one undefined: line plus no harness/spawn error in the same log. Neither first-attempt console survives on disk — the reruns wrote over the same paths — so this is registered as a gap in the evidence rather than as a kept failure',
  total_rows: rows.length,
  command_rows: commands.length,
  pass_fail_gate_rows: commands.length,
  snapshot_rows: snapshots.length,
  preserved_failure_rows: preserved.length,
  assertion_rows: assertions.length,
  pass_fail_gates_with_nonzero_exit: failedGates.length,
  gate_rows_without_exit_marker: commands.filter((r) => r.exit === null).map((r) => r.name),
  files_touched_this_round: backendRec.this_round_files,
  migrations_added_this_round: Number(first('h07g7c-migration-continuity.txt', /this_round_added_migrations=(\d+)/)),
  current_schema_version: Number(first('h07g7c-migration-continuity.txt', /const=(\d+)/)),
  migration_files: Number(first('h07g7c-migration-continuity.txt', /migration_files=(\d+)/)),
  worktree_at_battery_time: Object.fromEntries(lines('h07g7c-worktree.txt').filter((l) => l.includes('=')).map((l) => [l.split('=')[0], l.split('=')[1]])),
  extra_logs_not_ledger_rows: EXTRA_LOGS,
  written_after_a_run_begins: NON_ROW_OUTPUTS,
  unaccounted_logs: unaccounted,
  rows,
};

const txt = [
  `H07 slice seven (contract 前置第 5 条 · eight service methods) · gate ledger · round h07g7c`,
  `code landed ${summary.code_landing}; progress entry ${summary.progress_entry_stamp}`,
  `${rows.length} rows: ${commands.length} command rows + ${snapshots.length} snapshots + ${preserved.length} preserved failures + ${assertions.length} assertion rows derived from records already on disk`,
  `log capture window measured from disk: ${summary.log_capture_window} (Asia/Hong_Kong); captured= is the moment each log entered this directory, at or after the command finished`,
  `battery: ${summary.battery_window}`,
  `${summary.execution}`,
  `${summary.documentation_gate_runs}`,
  `${summary.battery_crash_runs}`,
  `no migration was added this round: migration_files=${summary.migration_files}, CurrentSchemaVersion=${summary.current_schema_version}, this_round_added_migrations=${summary.migrations_added_this_round}`,
  `all ${onDisk.length} h07g7c .txt files on disk are accounted for: ${claimed.size} as ledger rows, ${EXTRA_LOGS.length} declared tool consoles and ${NON_ROW_OUTPUTS.length} declared outputs written after a run begins (including this ledger's own file, which the first version of this check did not exempt and so made itself unrunnable twice)`,
  failedGates.length === 0
    ? `all ${commands.length} pass/fail command gates exit=0 (snapshots, preserved failures and derived rows are classified separately, so the header cannot report a by-design failure as a gate failure)`
    : `NONZERO EXITS among command rows: ${failedGates.map((r) => `${r.name}=${r.exit}`).join(', ')}`,
  '',
  `logs that are not ledger rows:`,
  ...EXTRA_LOGS.map((e) => `  - ${e}`),
  `files a rerun writes after it begins (declared so the inventory check can fire on anything else):`,
  ...NON_ROW_OUTPUTS.map((e) => `  - ${e}`),
  '',
  ...rows.map((r) => `${r.kind === 'assertions' ? 'derived' : r.kind === 'snapshot' ? 'snapshot' : r.kind === 'preserved' ? 'kept-failure' : `exit=${r.exit}`}  ${r.captured ?? 'from record'}  ${r.name}  [${r.log ?? r.derived_from}]  ${r.detail}`),
].join('\r\n') + '\r\n';

fs.writeFileSync(path.join(root, ev, 'h07g7c-gates-summary.json'), JSON.stringify(summary, null, 2) + '\n');
fs.writeFileSync(path.join(root, ev, 'h07g7c-gates-summary.txt'), txt);
console.log(`rows=${rows.length} commands=${commands.length} snapshots=${snapshots.length} preserved=${preserved.length} assertions=${assertions.length} nonzero=${failedGates.length} txt_on_disk=${onDisk.length} unaccounted=${unaccounted.length} window=${summary.log_capture_window} battery=${summary.battery_window}`);

// H07 slice seven (contract gap #8): the gate ledger. Like the previous segment, this round ran its
// gates one command at a time rather than through one battery script, so the ledger is re-derived from
// the logs already on disk instead of retyped — a row that cannot be re-derived is a row that does not
// belong in the ledger. Read-only apart from its own two output files.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7b-gates-summary.mjs
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const ev = 'docs/active/tests/evidence/resourcefs-2026-10-11';
const hk = (ms) => new Date(ms + 8 * 3600e3).toISOString().slice(0, 19).replace('T', ' ');
const capture = (name) => hk(fs.statSync(path.join(root, ev, name)).mtimeMs);
const read = (name) => fs.readFileSync(path.join(root, ev, name), 'utf8').replace(/\r/g, '');
const lines = (name) => read(name).split('\n').filter((l) => l !== '');
const exitOf = (name) => {
  // The marker a run appends sits alone on its last line. Taking the *first* `exit=` in the file read a
  // quoted sentence inside an assertion's own detail («33道门禁全部 exit=0») as that run's status, which
  // turned a preserved failure log into a row claiming exit 0.
  const all = [...read(name).matchAll(/^exit=(-?\d+)[ \t]*$/gm)];
  return all.length ? Number(all[all.length - 1][1]) : null;
};
const count = (name, re) => lines(name).filter((l) => re.test(l)).length;
const first = (name, re) => (read(name).match(re) ?? [])[1];

const rows = [];
const row = (name, kind, log, detail, extra = {}) =>
  rows.push({ name, kind, log, exit: log ? exitOf(log) : null, captured: log ? capture(log) : null, detail, ...extra });

row('store focused regression (4 tombstone-identity cases)', 'command', 'h07g7b-store-focus.txt',
  `--- PASS=${count('h07g7b-store-focus.txt', /^--- PASS/)} FAIL=${count('h07g7b-store-focus.txt', /^--- FAIL|^FAIL/)} SKIP=${count('h07g7b-store-focus.txt', /SKIP/)} ok_line=${lines('h07g7b-store-focus.txt').find((l) => l.startsWith('ok'))}`);
row('store full-package regression, no cache', 'command', 'h07g7b-store-full.txt',
  lines('h07g7b-store-full.txt').find((l) => l.startsWith('ok')));
row('backend full regression, no cache (-p 1)', 'command', 'h07g7b-backend.txt',
  `ok_packages=${count('h07g7b-backend.txt', /^ok/)} no_test_files=${count('h07g7b-backend.txt', /no test files/)} FAIL=${count('h07g7b-backend.txt', /FAIL/)} slowest=${lines('h07g7b-backend.txt').filter((l) => l.startsWith('ok')).map((l) => l.split('\t').pop()).sort((a, b) => parseFloat(b) - parseFloat(a)).slice(0, 3).join(',')}`);
row('resourcefs module tests (GOWORK=off)', 'command', 'h07g7b-module-tests.txt',
  `ok_packages=${count('h07g7b-module-tests.txt', /^ok/)}`);
row('resourcefs module vet', 'command', 'h07g7b-module-vet.txt',
  `output_lines=${lines('h07g7b-module-vet.txt').filter((l) => !l.startsWith('exit=')).length}`);
row('regexp2 native tests', 'command', 'h07g7b-native.txt',
  `ok_packages=${count('h07g7b-native.txt', /^ok/)} no_test_files=${count('h07g7b-native.txt', /no test files/)}`);
row('regexp2 native vet', 'command', 'h07g7b-native-vet.txt',
  `output_lines=${lines('h07g7b-native-vet.txt').filter((l) => !l.startsWith('exit=')).length}`);
row('go build ./... (apps/server)', 'command', 'h07g7b-server-build.txt',
  `output_lines=${lines('h07g7b-server-build.txt').filter((l) => !l.startsWith('exit=')).length}`);
row('go vet ./... (apps/server)', 'command', 'h07g7b-server-vet.txt',
  `output_lines=${lines('h07g7b-server-vet.txt').filter((l) => !l.startsWith('exit=')).length}`);
row('go mod verify (apps/server)', 'command', 'h07g7b-server-modverify.txt',
  lines('h07g7b-server-modverify.txt')[0]);
row('go mod verify (modules/resourcefs)', 'command', 'h07g7b-module-modverify.txt',
  lines('h07g7b-module-modverify.txt')[0]);
row('gofmt over the four changed Go files', 'command', 'h07g7b-gofmt.txt',
  `output_lines=${lines('h07g7b-gofmt.txt').filter((l) => !l.startsWith('exit=')).length}`);
row('web3 contract suite (node --test tests/*.test.mjs)', 'command', 'h07g7b-web3-suite.txt',
  `pass=${first('h07g7b-web3-suite.txt', /ℹ pass (\d+)/)} fail=${first('h07g7b-web3-suite.txt', /ℹ fail (\d+)/)} tests=${first('h07g7b-web3-suite.txt', /ℹ tests (\d+)/)}`);
row('web3 typecheck (tsc --noEmit)', 'command', 'h07g7b-web3-tsc.txt',
  `output_lines=${lines('h07g7b-web3-tsc.txt').filter((l) => !l.startsWith('exit=') && !l.startsWith('npm notice')).length}`);
row('web3 production build', 'command', 'h07g7b-web3-build.txt',
  `built_in=${first('h07g7b-web3-build.txt', /built in ([\d.]+)s/)}s modules=${first('h07g7b-web3-build.txt', /(\d+) modules transformed/)}`);
row('documentation-truth gate (code anchors + claims of absence)', 'command', 'h07g7b-doc-anchors.txt',
  lines('h07g7b-doc-anchors.txt').find((l) => l.startsWith('total=')));

row('worktree discipline snapshot', 'snapshot', 'h07g7b-worktree.txt',
  lines('h07g7b-worktree.txt').join(' | '));
row('migration continuity snapshot (44 files, no gaps, constant 44)', 'snapshot', 'h07g7b-migration-continuity.txt',
  lines('h07g7b-migration-continuity.txt').join(' | '));

row('test-first red, kept as the failure it was', 'preserved', 'h07g7b-store-red.txt',
  `build-failures=${count('h07g7b-store-red.txt', /ProjectFileGoneByEntryID undefined/)} undefined_found=${count('h07g7b-store-red.txt', /undefined: found/)} — the four tombstone cases were written before the port existed, so the package did not compile; this is the red the green above answers, not a defective gate`);
row('documentation gate red: docs not yet synced, kept', 'preserved', 'h07g7b-doc-anchors-red-docs-not-synced.txt',
  lines('h07g7b-doc-anchors-red-docs-not-synced.txt').find((l) => l.startsWith('total=')) + ' — 6 failures, all of them the four live documents still speaking of schema 43 plus the history report not existing yet; the gate was correct and the docs were the thing to fix');
row('documentation gate red: its own over-broad line window, kept', 'preserved', 'h07g7b-doc-anchors-red-fixed-line-window.txt',
  lines('h07g7b-doc-anchors-red-fixed-line-window.txt').find((l) => l.startsWith('total=')) + ' — the live-HANDOFF check read 30 lines from the top and therefore inherited the previous segment「仍是43」, a sentence that was true when written; the window was bounded between the two「## 当前实施会话」headings, the assertion itself was not loosened');
row('documentation gate red: it forbade a quotation of the claim it polices, kept', 'preserved', 'h07g7b-doc-anchors-red-quoted-refutation.txt',
  lines('h07g7b-doc-anchors-red-quoted-refutation.txt').find((l) => l.startsWith('total=')) + ' — with the window now bounded, the live section still went red because it quotes that refuted sentence in order to record the fix; the rule became per-occurrence (each mention survives only if the same passage refutes it, a bare "the constant is still 43" still fails), measured on the current tree as mentions=1 unrefuted=0');

const backendRec = JSON.parse(read('h07g7b-backend-verification.json'));
const frontendRec = JSON.parse(read('h07g7b-frontend-verification.json'));
row('backend source fingerprint vs h07g7a', 'assertions', null,
  `now=${backendRec.fingerprints.vs_h07g7a.now_count} baseline=${backendRec.fingerprints.vs_h07g7a.baseline_count} added=${backendRec.fingerprints.vs_h07g7a.added} changed=${backendRec.fingerprints.vs_h07g7a.changed} removed=${backendRec.fingerprints.vs_h07g7a.removed} unchanged=${backendRec.fingerprints.vs_h07g7a.unchanged} not_declared=${backendRec.fingerprints.vs_h07g7a.not_declared_by_this_round.length} declared_not_in_delta=${backendRec.fingerprints.vs_h07g7a.declared_not_in_delta.length}`,
  { derived_from: 'h07g7b-backend-verification.json' });
row('backend source fingerprint vs h02d-icon-bytes', 'assertions', null,
  `now=${backendRec.fingerprints.vs_h02d.now_count} baseline=${backendRec.fingerprints.vs_h02d.baseline_count} added=${backendRec.fingerprints.vs_h02d.added} changed=${backendRec.fingerprints.vs_h02d.changed} unchanged=${backendRec.fingerprints.vs_h02d.unchanged} leftovers=${backendRec.fingerprints.vs_h02d.not_declared_by_this_round.length} attributed_to_prior_rounds=${backendRec.fingerprints.vs_h02d.leftover_attribution.length} unattributed=${backendRec.fingerprints.vs_h02d.unattributed}`,
  { derived_from: 'h07g7b-backend-verification.json' });
row('frontend source fingerprint vs both baselines', 'assertions', null,
  `now=${frontendRec.fingerprints.vs_h07g7a.now_count} changed=${frontendRec.fingerprints.vs_h07g7a.changed} added=${frontendRec.fingerprints.vs_h07g7a.added} removed=${frontendRec.fingerprints.vs_h07g7a.removed} vs_h02d_changed=${frontendRec.fingerprints.vs_h02d.changed}`,
  { derived_from: 'h07g7b-frontend-verification.json' });

const commands = rows.filter((r) => r.kind === 'command');
const snapshots = rows.filter((r) => r.kind === 'snapshot');
const preserved = rows.filter((r) => r.kind === 'preserved');
const assertions = rows.filter((r) => r.kind === 'assertions');
const failedGates = commands.filter((r) => r.exit !== 0);

const captured = rows.filter((r) => r.captured).map((r) => r.captured).sort();

const summary = {
  round: 'h07g7b',
  scope: 'H07 slice seven (contract half): gap #8 settled as 410 kept, migration 0044 copies the retired entry_id onto the delete tombstone, store gains ProjectFileGoneByEntryID',
  code_landing: '2026-10-11 08:41:38 store.go / 08:41:55 0044 migration / 08:42:12 project_file_delete.go / 08:42:31 project_file_identity.go (measured as file mtimes; the test file project_file_delete_identity_test.go was written before them as the red)',
  progress_entry_stamp: "2026-10-11 08:57:56 (a clock reading taken one second before the document chain was written; the documents' real mtimes are measured by the closing verifier)",
  log_capture_window: `${captured[0]} -> ${captured[captured.length - 1]}`,
  timezone: 'Asia/Hong_Kong',
  execution: 'gates ran one command at a time, not as a single battery; this ledger is re-derived from the logs by this script, so every detail below is parsed from a file rather than retyped, and captured= is the moment each log entered this directory (at or after the command finished)',
  documentation_gate_runs: "the documentation-truth gate ran more times than it left logs: four runs are on disk — the 47-assertion red kept as h07g7b-doc-anchors-red-docs-not-synced.txt, the 49-assertion red kept as h07g7b-doc-anchors-red-fixed-line-window.txt, the 49-assertion red kept as h07g7b-doc-anchors-red-quoted-refutation.txt, and the final green h07g7b-doc-anchors.txt (49/49). Any other run went to that same green path and was overwritten, so this round claims no time for it",
  total_rows: rows.length,
  command_rows: commands.length,
  pass_fail_gate_rows: commands.length,
  snapshot_rows: snapshots.length,
  preserved_failure_rows: preserved.length,
  assertion_rows: assertions.length,
  pass_fail_gates_with_nonzero_exit: failedGates.length,
  gate_rows_without_exit_marker: commands.filter((r) => r.exit === null).map((r) => r.name),
  files_touched_this_round: backendRec.this_round_files,
  migrations_added_this_round: 1,
  extra_logs_not_ledger_rows: ['h07g7b-fingerprint-console.txt (the source-fingerprint recorder speaking about its own run)'],
  rows,
};

const txt = [
  `H07 slice seven (contract half) · gate ledger · round h07g7b`,
  `code landed ${summary.code_landing}; progress entry ${summary.progress_entry_stamp}`,
  `${rows.length} rows: ${commands.length} command rows + ${snapshots.length} snapshots + ${preserved.length} preserved failures + ${assertions.length} assertion rows derived from records already on disk`,
  `log capture window measured from disk: ${summary.log_capture_window} (Asia/Hong_Kong); captured= is at or after the command finished`,
  `${summary.documentation_gate_runs}`,
  failedGates.length === 0
    ? `all ${commands.length} pass/fail command gates exit=0 (snapshots and preserved failures are classified separately, so the header cannot report a by-design nonzero exit as a gate failure)`
    : `NONZERO EXITS among command rows: ${failedGates.map((r) => `${r.name}=${r.exit}`).join(', ')}`,
  '',
  ...rows.map((r) => `${r.kind === 'assertions' ? 'derived' : r.kind === 'snapshot' ? 'snapshot' : r.kind === 'preserved' ? 'kept-failure' : `exit=${r.exit}`}  ${r.captured ?? 'from record'}  ${r.name}  [${r.log ?? r.derived_from}]  ${r.detail}`),
].join('\r\n') + '\r\n';

fs.writeFileSync(path.join(root, ev, 'h07g7b-gates-summary.json'), JSON.stringify(summary, null, 2) + '\n');
fs.writeFileSync(path.join(root, ev, 'h07g7b-gates-summary.txt'), txt);
console.log(`rows=${rows.length} commands=${commands.length} snapshots=${snapshots.length} preserved=${preserved.length} assertions=${assertions.length} nonzero=${failedGates.length} window=${summary.log_capture_window}`);

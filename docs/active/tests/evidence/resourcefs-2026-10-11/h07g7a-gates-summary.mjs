// H07 slice seven (store half): the gate ledger. This round ran its gates one command at a time rather
// than through one battery script, so the ledger is derived from the logs already on disk instead of
// retyped — a row that cannot be re-derived is a row that does not belong in the ledger.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7a-gates-summary.mjs
//
// Read-only apart from its own two output files.
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const ev = 'docs/active/tests/evidence/resourcefs-2026-10-11';
const hk = (ms) => new Date(ms + 8 * 3600e3).toISOString().slice(0, 19).replace('T', ' ');
const capture = (name) => hk(fs.statSync(path.join(root, ev, name)).mtimeMs);
const read = (name) => fs.readFileSync(path.join(root, ev, name), 'utf8').replace(/\r/g, '');
const lines = (name) => read(name).split('\n').filter((l) => l !== '');
const exitOf = (name) => {
  const m = read(name).match(/exit=(-?\d+)/);
  return m ? Number(m[1]) : null;
};
const count = (name, re) => lines(name).filter((l) => re.test(l)).length;

const rows = [];
const row = (name, kind, log, detail, extra = {}) =>
  rows.push({ name, kind, log, exit: log ? exitOf(log) : null, captured: log ? capture(log) : null, detail, ...extra });

row('store focused regression (12 identity cases)', 'command', 'h07g7a-store-focus.txt',
  `--- PASS=${count('h07g7a-store-focus.txt', /^--- PASS/)} FAIL=${count('h07g7a-store-focus.txt', /FAIL/)} SKIP=${count('h07g7a-store-focus.txt', /SKIP/)} pkg=${lines('h07g7a-store-focus.txt').filter((l) => l.startsWith('ok')).join(',').split('\t')[1] ?? ''}`);
row('resourcefs module tests (GOWORK=off)', 'command', 'h07g7a-module-tests.txt',
  `ok_packages=${count('h07g7a-module-tests.txt', /^ok/)}`);
row('resourcefs module vet', 'command', 'h07g7a-module-vet.txt', `output_lines=${lines('h07g7a-module-vet.txt').filter((l) => !l.startsWith('exit=')).length}`);
row('regexp2 native tests', 'command', 'h07g7a-native.txt',
  `ok_packages=${count('h07g7a-native.txt', /^ok/)} no_test_files=${count('h07g7a-native.txt', /no test files/)}`);
row('regexp2 native vet', 'command', 'h07g7a-native-vet.txt', `output_lines=${lines('h07g7a-native-vet.txt').filter((l) => !l.startsWith('exit=')).length}`);
row('go build ./... (apps/server)', 'command', 'h07g7a-server-build.txt', `output_lines=${lines('h07g7a-server-build.txt').filter((l) => !l.startsWith('exit=')).length}`);
row('go vet ./... (apps/server)', 'command', 'h07g7a-server-vet.txt', `output_lines=${lines('h07g7a-server-vet.txt').filter((l) => !l.startsWith('exit=')).length}`);
row('backend full regression, no cache (-p 1)', 'command', 'h07g7a-backend.txt',
  `ok_packages=${count('h07g7a-backend.txt', /^ok/)} no_test_files=${count('h07g7a-backend.txt', /no test files/)} FAIL=${count('h07g7a-backend.txt', /FAIL/)}`);
row('go mod verify (apps/server)', 'command', 'h07g7a-server-modverify.txt', read('h07g7a-server-modverify.txt').split('\n')[0]);
row('go mod verify (modules/resourcefs)', 'command', 'h07g7a-module-modverify.txt', read('h07g7a-module-modverify.txt').split('\n')[0]);
row('gofmt over the four changed Go files', 'command', 'h07g7a-gofmt.txt', `output_lines=${lines('h07g7a-gofmt.txt').filter((l) => !l.startsWith('exit=')).length}`);
row('gofmt first attempt, kept as the failure it was', 'command', 'h07g7a-gofmt-broken-first-attempt.txt',
  `GetFileAttributesEx=${count('h07g7a-gofmt-broken-first-attempt.txt', /GetFileAttributesEx/)} (repo-relative paths run after cd apps/server; the script was fixed, not the assertion)`);
row('web3 contract suite (node --test tests/*.test.mjs)', 'command', 'h07g7a-web3-suite.txt',
  `pass=${(read('h07g7a-web3-suite.txt').match(/^ℹ pass (\d+)/m) ?? [])[1]} fail=${(read('h07g7a-web3-suite.txt').match(/^ℹ fail (\d+)/m) ?? [])[1]} tests=${(read('h07g7a-web3-suite.txt').match(/^ℹ tests (\d+)/m) ?? [])[1]}`);
row('web3 typecheck (npm test = tsc --noEmit)', 'command', 'h07g7a-web3-tsc.txt', `output_lines=${lines('h07g7a-web3-tsc.txt').filter((l) => !l.startsWith('exit=')).length}`);
row('web3 production build', 'command', 'h07g7a-web3-build.txt',
  `built=${(read('h07g7a-web3-build.txt').match(/built in ([\d.]+)s/) ?? [])[1]}s`);
row('worktree discipline snapshot', 'command', 'h07g7a-worktree.txt',
  read('h07g7a-worktree.txt').trim().split('\n').pop().trim());
row('migration continuity (43 files, no gaps, constant 43)', 'command', 'h07g7a-migration-continuity.txt',
  lines('h07g7a-migration-continuity.txt').join(' | '));

// The documentation gate is a command with its own log and exit code, so it is classified as one: an
// assertion row that fails must still show up in the nonzero tally.
row('documentation-truth gate (code anchors + claims of absence)', 'command', 'h07g7a-doc-anchors.txt',
  read('h07g7a-doc-anchors.txt').trim().split('\n').filter((l) => l.startsWith('total=')).join(''));
row('documentation gate own broken assertion, kept', 'command', 'h07g7a-doc-anchors-red-timestamp-assertion.txt',
  read('h07g7a-doc-anchors-red-timestamp-assertion.txt').trim().split('\n').filter((l) => /^(FAIL|total=)/.test(l)).join(' | ') + ' — the gate forbade the bare string 07:21, which the contract legitimately carries while recording that 07:21 was a wrong claim; the assertion was tightened to the dated form');
row('documentation gate green before the closing re-run', 'command', 'h07g7a-doc-anchors-green-before-the-close-rerun.txt',
  read('h07g7a-doc-anchors-green-before-the-close-rerun.txt').trim().split('\n').filter((l) => l.startsWith('total=')).join('') + ' — copied forward out of h07g7a-doc-anchors.txt at 08:11:34 so the superseded capture survives the re-run; its 41-assertion content is the run that preceded this segment writing its own correction sentences, and the assertion it went green on was still over-broad, it simply had not been contradicted yet. The row capture time is the copy time, not the run time');
row('documentation gate own over-broad dated-timestamp ban, kept', 'command', 'h07g7a-doc-anchors-red-overbroad-timestamp-ban.txt',
  read('h07g7a-doc-anchors-red-overbroad-timestamp-ban.txt').trim().split('\n').filter((l) => /^(FAIL|total=)/.test(l)).join(' | ') + ' — banning the dated form outright made the gate reject the very sentences that record it as refuted; the rule became per-occurrence (each mention must sit in a line that refutes it) and the checked file list grew from 3 to 5');
row('closing verifier first attempt, kept as the failure it was', 'command', 'h07g7a-close-first-attempt-crashed.txt',
  read('h07g7a-close-first-attempt-crashed.txt').trim().split('\n').filter((l) => /^(TypeError|task\.verification\.push|exit=)/.test(l)).join(' | ').slice(0, 220) + ' — the closing verifier pushed onto task.verification, which in state.json is a string status and not a list; it died after the two HANDOFF wording corrections landed and before it wrote state.json, so the state file, both fingerprint records and this ledger were untouched by that run. The row capture time is the moment the file was renamed into the kept-failure slot and got its exit marker, not the crash itself');
const backendRec = JSON.parse(read('h07g7a-backend-verification.json'));
const frontendRec = JSON.parse(read('h07g7a-frontend-verification.json'));
row('backend source fingerprint vs h07f-storage', 'assertions', null,
  `now=${backendRec.fingerprints.vs_h07f.now_count} added=${backendRec.fingerprints.vs_h07f.added} changed=${backendRec.fingerprints.vs_h07f.changed} removed=${backendRec.fingerprints.vs_h07f.removed} unchanged=${backendRec.fingerprints.vs_h07f.unchanged} not_declared=${backendRec.fingerprints.vs_h07f.not_declared_by_this_round.length} declared_not_in_delta=${backendRec.fingerprints.vs_h07f.declared_not_in_delta.length}`,
  { derived_from: 'h07g7a-backend-verification.json' });
row('backend source fingerprint vs h02d-icon-bytes', 'assertions', null,
  `now=${backendRec.fingerprints.vs_h02d.now_count} added=${backendRec.fingerprints.vs_h02d.added} changed=${backendRec.fingerprints.vs_h02d.changed} removed=${backendRec.fingerprints.vs_h02d.removed} unchanged=${backendRec.fingerprints.vs_h02d.unchanged} leftovers_attributed_to_prior_rounds=${backendRec.fingerprints.vs_h02d.not_declared_by_this_round.length}`,
  { derived_from: 'h07g7a-backend-verification.json' });
row('frontend source fingerprint vs both baselines', 'assertions', null,
  `now=${frontendRec.fingerprints.vs_h07f.now_count} changed=${frontendRec.fingerprints.vs_h07f.changed} added=${frontendRec.fingerprints.vs_h07f.added} removed=${frontendRec.fingerprints.vs_h07f.removed} vs_h02d_changed=${frontendRec.fingerprints.vs_h02d.changed}`,
  { derived_from: 'h07g7a-frontend-verification.json' });

const commands = rows.filter((r) => r.kind === 'command');
const assertions = rows.filter((r) => r.kind === 'assertions');
// Six rows are not pass/fail gates: two are snapshots of the tree (worktree, migrations) and four are
// preserved failures kept because they record a broken script, not a defective tree. Classifying them here
// keeps the header from reporting "nonzero exits" that are by design.
const snapshots = new Set(['worktree discipline snapshot', 'migration continuity (43 files, no gaps, constant 43)']);
const preserved = new Set(['gofmt first attempt, kept as the failure it was', 'documentation gate own broken assertion, kept', 'documentation gate own over-broad dated-timestamp ban, kept', 'closing verifier first attempt, kept as the failure it was']);
const gates = commands.filter((r) => !snapshots.has(r.name) && !preserved.has(r.name));
const failed = gates.filter((r) => r.exit !== 0);

const captured = rows.filter((r) => r.captured).map((r) => r.captured).sort();
const late = ['h07g7a-backend.txt', 'h07g7a-native.txt', 'h07g7a-web3-suite.txt', 'h07g7a-web3-tsc.txt', 'h07g7a-web3-build.txt'];

const summary = {
  round: 'h07g7a',
  scope: 'H07 slice seven (store half): entry_id minted on the write path, rename carries it, five addressing/registration ports',
  code_landing: '2026-10-11 07:14:21 journal / 07:14:42 rename / 07:29:49 identity.go (last edit was a comment)',
  progress_entry_stamp: '2026-10-11 07:33:50',
  declared_gate_window: 'command gates captured 07:35:34 -> 07:46:06. The documentation-truth gate ran six times; only four of those runs leave a timestamp on disk: the red kept as h07g7a-doc-anchors-red-timestamp-assertion.txt (capture mtime 07:53:57, the AddOutbox red was overwritten by a later run and that log is gone — a lapse disclosed, not hidden), the green it was fixed into (preserved only as the content copied forward into h07g7a-doc-anchors-green-before-the-close-rerun.txt at 08:11:34, so that run has no surviving timestamp of its own), the red the closing re-run produced at 08:11:40 (h07g7a-doc-anchors-red-overbroad-timestamp-ban.txt: the surviving assertion still banned the dated form outright and therefore rejected the sentences that record the refutation), and the green after the rule was tightened to per-occurrence at 08:12:01 (43 assertions over 5 documents). Row capture times therefore extend past 07:46:06, and the ledger reflects the final green run. The newest kept failure is not the documentation gate: h07g7a-close-first-attempt-crashed.txt is the first run of the closing verifier itself, which threw after its two HANDOFF wording corrections and before it wrote state.json, so the state file and this ledger were untouched by it — that archive is why log_capture_window ends later than 08:12:01',
  log_capture_window: `${captured[0]} -> ${captured[captured.length - 1]}`,
  timezone: 'Asia/Hong_Kong',
  execution: 'gates ran one command at a time, not as a single battery; the ledger is re-derived from the logs by this script, and captured= is the moment each log entered this directory, which is at or after the command finished',
  reruns_after_capture: {
    which: late,
    why: 'their first capture carried no exit marker, so they were re-run on an unchanged code tree with the marker appended; the unmarked captures are not kept',
    tree_unchanged_proof: 'the four declared Go files hash identically to h07g7a-backend-verification.json, which was written before these reruns',
  },
  total_rows: rows.length,
  command_rows: commands.length,
  assertion_rows: assertions.length,
  pass_fail_gates_with_nonzero_exit: failed.length,
  pass_fail_gate_rows: gates.length,
  snapshot_rows: [...snapshots],
  preserved_failure_rows: [...preserved],
  gate_rows_without_exit_marker: gates.filter((r) => r.exit === null).map((r) => r.name),
  files_touched_this_round: backendRec.this_round_files,
  migrations_added_this_round: 0,
  rows,
};

const txt = [
  `H07 slice seven (store half) · gate ledger · round ${summary.round}`,
  `code landed ${summary.code_landing}; progress entry ${summary.progress_entry_stamp}`,
  `gate window as defended by disk: ${summary.declared_gate_window}`,
  `${rows.length} rows: ${commands.length} command rows (each has its own log) + ${assertions.length} assertion rows (derived from data already on disk)`,
  `of the command rows, ${gates.length} are pass/fail gates, ${snapshots.size} are snapshots (worktree, migrations) and ${preserved.size} are preserved failures of the gate/verifier scripts themselves (gofmt's repo-relative path bug, exit=2; the documentation gate banning the bare 07:21, exit=1; the documentation gate still banning the dated form outright, exit=1; the closing verifier throwing on task.verification, exit=1) — all four were fixed in the scripts and no assertion was loosened`,
  `reruns: ${late.length} gates were re-run once to append their exit marker (${late.map((l) => l.replace('h07g7a-', '').replace('.txt', '')).join(', ')})`,
  failed.length === 0 ? `all ${gates.length} pass/fail gates exit=0` : `NONZERO EXITS: ${failed.map((r) => `${r.name}=${r.exit}`).join(', ')}`,
  '',
  ...rows.map((r) => `${r.kind === 'command' ? `exit=${r.exit}` : 'derived'}  ${r.captured ?? 'from record'}  ${r.name}  [${r.log ?? r.derived_from}]  ${r.detail}`),
].join('\r\n') + '\r\n';

fs.writeFileSync(path.join(root, ev, 'h07g7a-gates-summary.json'), JSON.stringify(summary, null, 2) + '\n');
fs.writeFileSync(path.join(root, ev, 'h07g7a-gates-summary.txt'), txt);
console.log(`rows=${rows.length} commands=${commands.length} assertions=${assertions.length} gates=${gates.length} nonzero=${failed.length}`);

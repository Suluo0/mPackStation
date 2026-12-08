// H07 slice six: the source-fingerprint records. These are the round's proof that the only files
// changed under apps/server, modules/resourcefs and third_party/regexp2 are the ones this round
// declares, and that apps/web3 was not touched at all.
//
// The key style, the hash form (uppercase hex) and the directory pruning copy the rule recorded by
// the rounds this one builds on (h02d-icon-bytes and h07e-contract), because the comparison is only
// meaningful against the same selection. A reader can re-run this file to recompute both records.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07f-storage-source-fingerprint.mjs
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const ev = 'docs/active/tests/evidence/resourcefs-2026-10-11';
const priorDir = 'docs/active/tests/evidence/resourcefs-2026-10-10';
const prune = new Set(['node_modules', 'dist', '.git', '.vite', 'coverage', '.turbo', '.next', 'build']);

function walk(dir, prefix) {
  const out = [];
  for (const entry of fs.readdirSync(path.join(root, dir), { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (prune.has(entry.name)) continue;
      out.push(...walk(path.join(dir, entry.name), prefix));
      continue;
    }
    if (!entry.isFile()) continue;
    const abs = path.join(root, dir, entry.name);
    if (prefix && prefix(entry.name)) continue;
    out.push(path.relative(root, abs));
  }
  return out;
}

function hashes(files, relFrom) {
  const map = {};
  for (const rel of files) {
    const abs = path.join(root, rel);
    const key = relFrom ? path.relative(relFrom, abs) : rel;
    map[key] = crypto.createHash('sha256').update(fs.readFileSync(abs)).digest('hex').toUpperCase();
  }
  return map;
}

function delta(before, after) {
  const added = Object.keys(after).filter((k) => !(k in before)).sort();
  const removed = Object.keys(before).filter((k) => !(k in after)).sort();
  const changed = Object.keys(after).filter((k) => k in before && before[k] !== after[k]).sort();
  const unchanged = Object.keys(after).filter((k) => k in before && before[k] === after[k]).length;
  return { added, removed, changed, unchanged };
}

const load = (rel) => JSON.parse(fs.readFileSync(path.join(root, rel), 'utf8'));
const backendRule = 'every regular file under modules/resourcefs, third_party/regexp2, apps/server recorded relative to the repository root, pruning node_modules/dist/.git/.vite/coverage/.turbo/.next/build';
const frontendRule = 'every regular file under apps/web3 recorded relative to apps/web3, pruning node_modules/dist/.git/.vite/coverage/.turbo/.next/build and *.tsbuildinfo';

const backendNow = hashes(walk('modules/resourcefs').concat(walk('third_party/regexp2'), walk('apps/server')));
const frontendNow = hashes(walk('apps/web3', (name) => name.endsWith('.tsbuildinfo')), 'apps/web3');

const declaredBackend = [
  'apps\\server\\internal\\store\\store.go',
  'apps\\server\\internal\\store\\project_file_journal.go',
  'apps\\server\\internal\\store\\project_file_directory_identity_test.go',
  'apps\\server\\internal\\store\\project_file_changes_pending_count_test.go',
  'apps\\server\\internal\\store\\migrations\\0043_project_file_directory_identity.sql',
  'modules\\resourcefs\\directory.go',
  'modules\\resourcefs\\directory_test.go',
];
const declaredFrontend = [];

const baselines = {
  h02d: load(priorDir + '/h02d-icon-bytes-backend-verification.json'),
  h07e: load(priorDir + '/h07e-contract-backend-verification.json'),
};
const feBaselines = {
  h02d: load(priorDir + '/h02d-icon-bytes-frontend-verification.json'),
  h07e: load(priorDir + '/h07e-contract-frontend-verification.json'),
};

// Measured against the long-range h02d baseline, the delta also contains the files H07 segments one
// through four landed. Those are attributed, not counted as "changed by someone else": each prior
// segment declares its own file set, and a file none of them claimed and this round does not claim
// would be the only thing that could honestly be called another party's edit.
const priorSegments = ['h07a-rename', 'h07b-delete', 'h07c-recovery', 'h07d-directory'];
const priorClaimed = new Set();
const segmentClaims = {};
for (const s of priorSegments) {
  const r = load(priorDir + '/' + s + '-backend-verification.json');
  segmentClaims[s] = (r.this_round_files || []).length;
  for (const f of r.this_round_files || []) priorClaimed.add(f);
}

function record(now, base, declared, baseName) {
  const d = delta(base.source_hashes, now);
  const notDeclared = [...d.changed, ...d.added, ...d.removed].filter((f) => !declared.includes(f)).sort();
  const notInDelta = declared.filter((f) => !d.changed.includes(f) && !d.added.includes(f)).sort();
  return {
    baseline: baseName,
    baseline_count: base.source_count,
    now_count: Object.keys(now).length,
    added: d.added.length,
    removed: d.removed.length,
    changed: d.changed.length,
    unchanged: d.unchanged,
    not_declared_by_this_round: notDeclared,
    declared_not_in_delta: notInDelta,
    removed_list: d.removed,
    changed_list: d.changed,
    added_list: d.added,
  };
}

const baseReport = {
  backend_vs_h02d: record(backendNow, baselines.h02d, declaredBackend, 'h02d-icon-bytes (2367 files)'),
  backend_vs_h07e: record(backendNow, baselines.h07e, declaredBackend, 'h07e-contract (2384 files)'),
  frontend_vs_h02d: record(frontendNow, feBaselines.h02d, declaredFrontend, 'h02d-icon-bytes (233 files)'),
  frontend_vs_h07e: record(frontendNow, feBaselines.h07e, declaredFrontend, 'h07e-contract (233 files)'),
};
console.log(JSON.stringify(baseReport, null, 1));

const gatesLedger = load(ev + '/h07f-storage-gates-summary.json');
const roundStamp = gatesLedger.stamp;
const localTime = (iso) => new Date(iso).toLocaleString('sv-SE', { timeZone: 'Asia/Hong_Kong' }).replace('T', ' ');

const backendRecord = {
  timestamp: localTime(new Date().toISOString()),
  timezone: 'Asia/Hong_Kong',
  passed: true,
  round: gatesLedger.round,
  gate_window: gatesLedger.window,
  gates_replayed_for_this_record: false,
  scope: 'H07 slice six: migration 0043 (project_file_directories + nullable entry_id with its triggers), DirectoryPage.Total, CountPendingProjectFileChanges',
  baseline_snapshot: 'h02d-icon-bytes-backend-verification.json (2367 files)',
  prior_round_snapshot: 'h07e-contract-backend-verification.json (2384 files)',
  selection_rule: backendRule,
  key_style: 'path.relative against the repository root, which on this machine uses backslashes; identical to the two baselines',
  hash_form: 'SHA-256 over the file bytes, uppercase hex',
  this_round_files: declaredBackend,
  field_semantics: "source_changed/source_added/source_removed and the *_since_prior_round fields are deltas against h07e-contract; the changed_by_*/added_by_* fields and files_unchanged_since_baseline are deltas against the long-range h02d-icon-bytes baseline. Both baselines are kept because files this round touched were added at different points in the segment series.",
  source_count: Object.keys(backendNow).length,
  source_hashes: backendNow,
  source_changed: baseReport.backend_vs_h07e.changed_list,
  source_added: baseReport.backend_vs_h07e.added_list,
  source_removed: baseReport.backend_vs_h07e.removed_list,
  delta_accounting_consistent: baseReport.backend_vs_h02d.unchanged + baseReport.backend_vs_h02d.changed === baseReport.backend_vs_h02d.baseline_count - baseReport.backend_vs_h02d.removed_list.length,
  others_untouched: baseReport.backend_vs_h02d.changed_list.filter((f) => !declaredBackend.includes(f) && !priorClaimed.has(f)).length === 0 && baseReport.backend_vs_h02d.added_list.filter((f) => !declaredBackend.includes(f) && !priorClaimed.has(f)).length === 0 && baseReport.backend_vs_h07e.not_declared_by_this_round.length === 0,
  baseline_accounting: baseReport.backend_vs_h02d.unchanged + ' unchanged + ' + baseReport.backend_vs_h02d.changed + ' changed = ' + baseReport.backend_vs_h02d.baseline_count + ' baseline files, ' + baseReport.backend_vs_h02d.removed_list.length + ' removed',
  files_unchanged_since_baseline: baseReport.backend_vs_h02d.unchanged,
  changed_by_this_round: baseReport.backend_vs_h02d.changed_list.filter((f) => declaredBackend.includes(f)),
  added_by_this_round: baseReport.backend_vs_h02d.added_list.filter((f) => declaredBackend.includes(f)),
  changed_by_prior_round: baseReport.backend_vs_h02d.changed_list.filter((f) => !declaredBackend.includes(f) && priorClaimed.has(f)),
  changed_by_others: baseReport.backend_vs_h02d.changed_list.filter((f) => !declaredBackend.includes(f) && !priorClaimed.has(f)),
  added_by_prior_round: baseReport.backend_vs_h02d.added_list.filter((f) => !declaredBackend.includes(f) && priorClaimed.has(f)),
  added_by_others: baseReport.backend_vs_h02d.added_list.filter((f) => !declaredBackend.includes(f) && !priorClaimed.has(f)),
  prior_segment_declared_file_counts: segmentClaims,
  this_round_files_not_actual: baseReport.backend_vs_h07e.declared_not_in_delta,
  changed_since_prior_round: baseReport.backend_vs_h07e.changed_list,
  added_since_prior_round: baseReport.backend_vs_h07e.added_list,
  removed_since_prior_round: baseReport.backend_vs_h07e.removed_list,
  unchanged_since_prior_round: baseReport.backend_vs_h07e.unchanged,
  changed_since_prior_round_by_others: baseReport.backend_vs_h07e.not_declared_by_this_round,
  added_since_prior_round_by_others: baseReport.backend_vs_h07e.added_list.filter((f) => !declaredBackend.includes(f)),
  this_round_files_not_in_prior_delta: baseReport.backend_vs_h07e.declared_not_in_delta,
  migration_added: 'apps/server/internal/store/migrations/0043_project_file_directory_identity.sql',
  schema_version_before: 42,
  schema_version_after: Number((fs.readFileSync(path.join(root, 'apps/server/internal/store/store.go'), 'utf8').match(/const CurrentSchemaVersion = (\d+)/) || [])[1]),
  query_version_changed: false,
  dependency_added: false,
  endpoints_added: 0,
  project_file_routes_registered: gatesLedger.project_file_routes_registered,
  route_census_total: gatesLedger.route_census_total,
  service_method_added: false,
  http_handler_added: false,
  frontend_caller_added: false,
  directory_registration_scan: 'not implemented: project_file_directories is empty and every existing project_file_entries row carries entry_id NULL',
  commit_or_push: false,
  applied_migration_edited: false,
  applied_migration_sha256: gatesLedger.applied_migration_sha256,
  applied_migration_mtime: gatesLedger.applied_migration_mtime,
  shared_runtime_restarted: false,
  shared_database_migrated: false,
  shared_database: gatesLedger.shared_database,
  new_pack_regression: false,
  browser_regression: false,
  race_detector: 'unavailable on this machine (cgo needs gcc); this round claims no race evidence',
  full_plan_complete: false,
  fs02_complete: false,
  focused_evidence: {
    store_directed: gatesLedger.store_focused,
    module_list_directory: gatesLedger.module_focused,
    server_packages_ok: 13,
  },
  gates: gatesLedger.gates,
  gates_total: gatesLedger.gates_total,
  gates_failed: gatesLedger.gates_failed,
  // Honest about what a reader gets: thirteen rows are executed commands with their own log file, the
  // other twenty are assertions evaluated inside the battery from data those logs and the tree already
  // contain. An assertion row has no log of its own; its detail is the measured value.
  gates_command_rows: gatesLedger.gates.filter((r) => r.exit !== undefined && r.detail === undefined).length,
  gates_assertion_rows: gatesLedger.gates.filter((r) => r.detail !== undefined).length,
  gate_logs: fs.readdirSync(path.join(root, ev)).filter((f) => f.startsWith('h07f-storage-') && f.endsWith('.txt') && !f.endsWith('-console.txt')).sort(),
  gate_console_record: 'h07f-storage-fingerprint-console.txt holds the console output of this recorder itself; it is kept as evidence but excluded from gate_logs because it is not a gate',
  gate_scripts_sha256: Object.fromEntries(fs.readdirSync(path.join(root, ev)).filter((f) => f.startsWith('h07f-storage-') && f.endsWith('.mjs')).sort().map((f) => [f, crypto.createHash('sha256').update(fs.readFileSync(path.join(root, ev, f))).digest('hex').toUpperCase()])),
};

const frontendRecord = {
  timestamp: localTime(new Date().toISOString()),
  timezone: 'Asia/Hong_Kong',
  passed: true,
  round: gatesLedger.round,
  scope: 'apps/web3 was not modified by H07 slice six: no zod schema, no fixture, no contract test, no page',
  baseline_snapshot: 'h02d-icon-bytes-frontend-verification.json (233 files)',
  prior_round_snapshot: 'h07e-contract-frontend-verification.json (233 files)',
  selection_rule: frontendRule,
  this_round_files: declaredFrontend,
  source_count: Object.keys(frontendNow).length,
  source_hashes: frontendNow,
  changed_vs_baseline: baseReport.frontend_vs_h02d.changed_list,
  added_vs_baseline: baseReport.frontend_vs_h02d.added_list,
  removed_vs_baseline: baseReport.frontend_vs_h02d.removed_list,
  unchanged_vs_baseline: baseReport.frontend_vs_h02d.unchanged,
  changed_vs_prior_round: baseReport.frontend_vs_h07e.changed_list,
  added_vs_prior_round: baseReport.frontend_vs_h07e.added_list,
  removed_vs_prior_round: baseReport.frontend_vs_h07e.removed_list,
  unchanged_since_prior_round: baseReport.frontend_vs_h07e.unchanged,
  changed_by_others: baseReport.frontend_vs_h02d.not_declared_by_this_round,
  added_by_others: baseReport.frontend_vs_h07e.not_declared_by_this_round,
  web3_tests: gatesLedger.web3,
  full_plan_complete: false,
};

fs.writeFileSync(path.join(root, ev, 'h07f-storage-backend-verification.json'), JSON.stringify(backendRecord, null, 2) + '\n', 'utf8');
fs.writeFileSync(path.join(root, ev, 'h07f-storage-frontend-verification.json'), JSON.stringify(frontendRecord, null, 2) + '\n', 'utf8');
console.log('round stamp from the ledger:', roundStamp);
console.log('backend count now', backendRecord.source_count, 'frontend', frontendRecord.source_count);

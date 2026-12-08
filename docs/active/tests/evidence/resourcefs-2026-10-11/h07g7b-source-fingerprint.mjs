// H07 slice seven-b part one (the tombstone identity): the source-fingerprint records. Same selection
// rule, same key style (path.relative against the repository root, backslashes on this machine) and same
// hash form (uppercase hex) as the records this round compares against, because the comparison is only
// meaningful against an identical selection. A reader can re-run this file to recompute both records:
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7b-source-fingerprint.mjs
//
// It writes only its own two files and never touches the records it reads.
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const ev = 'docs/active/tests/evidence/resourcefs-2026-10-11';
const priorDir = 'docs/active/tests/evidence/resourcefs-2026-10-10';
const prune = new Set(['node_modules', 'dist', '.git', '.vite', 'coverage', '.turbo', '.next', 'build']);

function walk(dir) {
  const out = [];
  for (const entry of fs.readdirSync(path.join(root, dir), { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (prune.has(entry.name)) continue;
      out.push(...walk(path.join(dir, entry.name)));
      continue;
    }
    if (!entry.isFile()) continue;
    out.push(path.relative(root, path.join(root, dir, entry.name)));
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
  return {
    added: Object.keys(after).filter((k) => !(k in before)).sort(),
    removed: Object.keys(before).filter((k) => !(k in after)).sort(),
    changed: Object.keys(after).filter((k) => k in before && before[k] !== after[k]).sort(),
    unchanged: Object.keys(after).filter((k) => k in before && before[k] === after[k]).length,
  };
}
const load = (rel) => JSON.parse(fs.readFileSync(path.join(root, rel), 'utf8'));

const backendNow = hashes(walk('modules/resourcefs').concat(walk('third_party/regexp2'), walk('apps/server')));
const frontendNow = hashes(walk('apps/web3').filter((f) => !f.endsWith('.tsbuildinfo')), 'apps/web3');

// The five files this segment says it touched: two new (the migration and its test) and three edits
// (the constant, the completion statement, the read port). Nothing else may appear in the delta against
// the slice-7a record, and nothing declared may be missing from it.
const declaredBackend = [
  'apps\\server\\internal\\store\\migrations\\0044_project_file_delete_entry_identity.sql',
  'apps\\server\\internal\\store\\project_file_delete_identity_test.go',
  'apps\\server\\internal\\store\\project_file_delete.go',
  'apps\\server\\internal\\store\\project_file_identity.go',
  'apps\\server\\internal\\store\\store.go',
];
const declaredFrontend = [];

const baselines = {
  h07g7a: load(ev + '/h07g7a-backend-verification.json'),
  h07g7aFront: load(ev + '/h07g7a-frontend-verification.json'),
  h07f: load(ev + '/h07f-storage-backend-verification.json'),
  h02d: load(priorDir + '/h02d-icon-bytes-backend-verification.json'),
  h02dFront: load(priorDir + '/h02d-icon-bytes-frontend-verification.json'),
};

// Every file the delta against the long-range baseline blames on "someone else" has to be answerable by
// a round that came after that baseline and declared the file itself. The declared lists are read from
// the rounds' own records, not retyped here.
const priorRounds = ['h07a-rename', 'h07b-delete', 'h07c-recovery', 'h07d-directory', 'h07e-contract'].map((n) => load(`${priorDir}/${n}-backend-verification.json`))
  .concat([baselines.h07f, baselines.h07g7a]);
const declaredByOthers = priorRounds.flatMap((r) => r.this_round_files || []);
const attribution = (list) => list.map((f) => ({ file: f, attributed_to: declaredByOthers.includes(f) ? 'a prior H07 round record' : 'UNATTRIBUTED' }));

function record(now, base, declared, baseName) {
  const d = delta(base.source_hashes, now);
  const leftovers = [...d.changed, ...d.added, ...d.removed].filter((f) => !declared.includes(f)).sort();
  return {
    baseline: baseName,
    baseline_count: base.source_count,
    now_count: Object.keys(now).length,
    added: d.added.length,
    removed: d.removed.length,
    changed: d.changed.length,
    unchanged: d.unchanged,
    added_list: d.added,
    removed_list: d.removed,
    changed_list: d.changed,
    not_declared_by_this_round: leftovers,
    declared_not_in_delta: declared.filter((f) => !d.changed.includes(f) && !d.added.includes(f)).sort(),
    leftover_attribution: attribution(leftovers),
    unattributed: attribution(leftovers).filter((a) => a.attributed_to === 'UNATTRIBUTED').length,
  };
}

const backend = {
  vs_h07g7a: record(backendNow, baselines.h07g7a, declaredBackend, `h07g7a-entry-identity-ports (${baselines.h07g7a.source_count} files)`),
  vs_h07f: record(backendNow, baselines.h07f, declaredBackend, `h07f-storage (${baselines.h07f.source_count} files)`),
  vs_h02d: record(backendNow, baselines.h02d, declaredBackend, `h02d-icon-bytes (${baselines.h02d.source_count} files)`),
};
const frontend = {
  vs_h07g7a: record(frontendNow, baselines.h07g7aFront, declaredFrontend, `h07g7a-entry-identity-ports (${baselines.h07g7aFront.source_count} files)`),
  vs_h02d: record(frontendNow, baselines.h02dFront, declaredFrontend, `h02d-icon-bytes (${baselines.h02dFront.source_count} files)`),
};

const hk = () => new Date().toLocaleString('sv-SE', { timeZone: 'Asia/Hong_Kong' }).replace('T', ' ');
const common = {
  timestamp: hk(),
  timezone: 'Asia/Hong_Kong',
  round: 'h07g7b',
  scope: 'H07 slice seven-b part one: contract gap 8 settled as 410, migration 0044 records the retired entry id on the delete tombstone, ProjectFileGoneByEntryID reads it back',
  code_landing: 'store.go 08:41:38 / 0044 + project_file_delete.go 08:41:55 / project_file_identity.go 08:42:12 / project_file_delete_identity_test.go 08:42:31 (Asia/Hong_Kong, measured file mtimes)',
  gate_window: 'command gates: the ledger h07g7b-gates-summary.txt lists each row with its own capture time; this record is written after the Go gates and before the documentation-truth gate is re-run against the synced documents.',
  gates_replayed_for_this_record: false,
  key_style: 'path.relative against the repository root (backslashes on this machine); identical to the baselines',
  hash_form: 'SHA-256 over the file bytes, uppercase hex',
  this_round_files: declaredBackend,
};

const backendRecord = {
  ...common,
  passed: backend.vs_h07g7a.not_declared_by_this_round.length === 0 && backend.vs_h07g7a.declared_not_in_delta.length === 0,
  selection_rule: 'every regular file under modules/resourcefs, third_party/regexp2, apps/server, pruning node_modules/dist/.git/.vite/coverage/.turbo/.next/build',
  source_count: Object.keys(backendNow).length,
  source_hashes: backendNow,
  fingerprints: backend,
};
const frontendRecord = {
  ...common,
  this_round_files: declaredFrontend,
  passed: frontend.vs_h07g7a.not_declared_by_this_round.length === 0 && frontend.vs_h07g7a.now_count === frontend.vs_h07g7a.baseline_count,
  selection_rule: 'every regular file under apps/web3 relative to apps/web3, pruning the same directories and *.tsbuildinfo',
  source_count: Object.keys(frontendNow).length,
  source_hashes: frontendNow,
  fingerprints: frontend,
};

fs.writeFileSync(path.join(root, ev, 'h07g7b-backend-verification.json'), JSON.stringify(backendRecord, null, 2) + '\n');
fs.writeFileSync(path.join(root, ev, 'h07g7b-frontend-verification.json'), JSON.stringify(frontendRecord, null, 2) + '\n');
console.log(JSON.stringify({
  backend_counts: { now: backend.vs_h07g7a.now_count, h07g7a: backend.vs_h07g7a.baseline_count, h02d: backend.vs_h02d.baseline_count },
  vs_h07g7a: { added: backend.vs_h07g7a.added, changed: backend.vs_h07g7a.changed, removed: backend.vs_h07g7a.removed, unchanged: backend.vs_h07g7a.unchanged, not_declared: backend.vs_h07g7a.not_declared_by_this_round.length, declared_not_in_delta: backend.vs_h07g7a.declared_not_in_delta.length },
  vs_h02d: { added: backend.vs_h02d.added, changed: backend.vs_h02d.changed, unchanged: backend.vs_h02d.unchanged, not_declared: backend.vs_h02d.not_declared_by_this_round.length, unattributed: backend.vs_h02d.unattributed },
  frontend: { now: frontend.vs_h07g7a.now_count, changed: frontend.vs_h07g7a.changed, added: frontend.vs_h07g7a.added, removed: frontend.vs_h07g7a.removed, vs_h02d_changed: frontend.vs_h02d.changed },
  backend_passed: backendRecord.passed,
  frontend_passed: frontendRecord.passed,
}, null, 1));

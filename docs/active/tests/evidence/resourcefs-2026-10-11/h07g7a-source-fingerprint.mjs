// H07 slice seven (store half): the source-fingerprint records. Same selection rule, same key style
// (path.relative against the repository root, backslashes on this machine) and same hash form
// (uppercase hex) as the records this round compares against, because the comparison is only
// meaningful against an identical selection. A reader can re-run this file to recompute both records:
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7a-source-fingerprint.mjs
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

// The four Go files this segment says it touched. Nothing else may appear in the delta against the
// segment-six record, and nothing declared may be missing from it.
const declaredBackend = [
  'apps\\server\\internal\\store\\project_file_identity.go',
  'apps\\server\\internal\\store\\project_file_identity_test.go',
  'apps\\server\\internal\\store\\project_file_journal.go',
  'apps\\server\\internal\\store\\project_file_rename.go',
];
const declaredFrontend = [];

const baselines = {
  h07f: load(ev + '/h07f-storage-backend-verification.json'),
  h07fFront: load(ev + '/h07f-storage-frontend-verification.json'),
  h02d: load(priorDir + '/h02d-icon-bytes-backend-verification.json'),
  h02dFront: load(priorDir + '/h02d-icon-bytes-frontend-verification.json'),
};

function record(now, base, declared, baseName) {
  const d = delta(base.source_hashes, now);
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
    not_declared_by_this_round: [...d.changed, ...d.added, ...d.removed].filter((f) => !declared.includes(f)).sort(),
    declared_not_in_delta: declared.filter((f) => !d.changed.includes(f) && !d.added.includes(f)).sort(),
  };
}

const backend = {
  vs_h07f: record(backendNow, baselines.h07f, declaredBackend, 'h07f-storage (2387 files)'),
  vs_h02d: record(backendNow, baselines.h02d, declaredBackend, 'h02d-icon-bytes (2367 files)'),
};
const frontend = {
  vs_h07f: record(frontendNow, baselines.h07fFront, declaredFrontend, 'h07f-storage (233 files)'),
  vs_h02d: record(frontendNow, baselines.h02dFront, declaredFrontend, 'h02d-icon-bytes (233 files)'),
};

const hk = () => new Date().toLocaleString('sv-SE', { timeZone: 'Asia/Hong_Kong' }).replace('T', ' ');
const common = {
  timestamp: hk(),
  timezone: 'Asia/Hong_Kong',
  round: 'h07g7a',
  scope: 'H07 slice seven (store half): entry_id minted on the write path, rename carries it, and the id-addressing and directory-registration ports',
  gate_window: 'command gates: 2026-10-11 07:35:34 -> 07:46:06 (Asia/Hong_Kong, measured as the capture times of the gate logs; a capture is at or after its command finished, and the five gates re-run at 07:42-07:45 are recorded in h07g7a-gates-summary.json). This record was written after that window, and the documentation-truth gate was re-run later still — its own capture time is in the ledger rows.',
  gates_replayed_for_this_record: false,
  key_style: 'path.relative against the repository root (backslashes on this machine); identical to the baselines',
  hash_form: 'SHA-256 over the file bytes, uppercase hex',
  this_round_files: declaredBackend,
};

const backendRecord = {
  ...common,
  passed: backend.vs_h07f.not_declared_by_this_round.length === 0 && backend.vs_h07f.declared_not_in_delta.length === 0,
  selection_rule: 'every regular file under modules/resourcefs, third_party/regexp2, apps/server, pruning node_modules/dist/.git/.vite/coverage/.turbo/.next/build',
  source_count: Object.keys(backendNow).length,
  source_hashes: backendNow,
  fingerprints: backend,
};
const frontendRecord = {
  ...common,
  this_round_files: declaredFrontend,
  passed: frontend.vs_h07f.not_declared_by_this_round.length === 0 && frontend.vs_h07f.now_count === frontend.vs_h07f.baseline_count,
  selection_rule: 'every regular file under apps/web3 relative to apps/web3, pruning the same directories and *.tsbuildinfo',
  source_count: Object.keys(frontendNow).length,
  source_hashes: frontendNow,
  fingerprints: frontend,
};

fs.writeFileSync(path.join(root, ev, 'h07g7a-backend-verification.json'), JSON.stringify(backendRecord, null, 2) + '\n');
fs.writeFileSync(path.join(root, ev, 'h07g7a-frontend-verification.json'), JSON.stringify(frontendRecord, null, 2) + '\n');
console.log(JSON.stringify({
  backend_vs_h07f: backend.vs_h07f,
  backend_counts: { now: backend.vs_h07f.now_count, h07f: backend.vs_h07f.baseline_count },
  frontend_vs_h07f: { now: frontend.vs_h07f.now_count, changed: frontend.vs_h07f.changed.length, added: frontend.vs_h07f.added.length, removed: frontend.vs_h07f.removed.length },
  backend_passed: backendRecord.passed,
  frontend_passed: frontendRecord.passed,
}, null, 1));

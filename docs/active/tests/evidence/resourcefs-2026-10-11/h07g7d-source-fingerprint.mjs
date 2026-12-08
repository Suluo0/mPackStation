// H07 slice seven (contract 前置第 6 条 · the eight HTTP endpoints): the source-fingerprint records. Same
// selection rule, same key style (path.relative against the repository root, backslashes on this machine) and
// same hash form (uppercase hex) as the records this round compares against, because a delta is only
// meaningful against an identical selection. A reader can re-run this file to recompute both records:
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7d-source-fingerprint.mjs
//
// It writes only its own two files and never touches the records it reads.
//
// Why this round needs the record more than most: the claim is "one line in httpapi.go plus two new files".
// A reader cannot tell that story from the diff of a dirty shared worktree with 3288 porcelain entries, so the
// delta against the previous round's hashes has to answer it — and the long-range delta has to keep answering
// it against a baseline several rounds old, with every other file attributed by name to the round that declared
// it.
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

// The three files this segment says it touched: two new (the route file and its transport suite) and one edit
// (the single registration call). Nothing else may appear in the delta against the previous round's record,
// and nothing declared may be missing from it.
const declaredBackend = [
  'apps\\server\\internal\\httpapi\\routes_project_files.go',
  'apps\\server\\internal\\httpapi\\routes_project_files_test.go',
  'apps\\server\\internal\\httpapi\\httpapi.go',
];
const declaredFrontend = [];

const baselines = {
  h07g7c: load(ev + '/h07g7c-backend-verification.json'),
  h07g7cFront: load(ev + '/h07g7c-frontend-verification.json'),
  h07g7b: load(ev + '/h07g7b-backend-verification.json'),
  h07g7bFront: load(ev + '/h07g7b-frontend-verification.json'),
  h02d: load(priorDir + '/h02d-icon-bytes-backend-verification.json'),
  h02dFront: load(priorDir + '/h02d-icon-bytes-frontend-verification.json'),
};

// Every file the delta against the long-range baseline blames on "someone else" has to be answerable by a
// round that came after that baseline and declared the file itself. The declared lists are read from the
// rounds' own records, not retyped here, and a round only counts as a claimant if it holds a hash for that
// exact path — a name in a list that never contained the file would be a free pass.
const priorRounds = [
  ['h07a-rename', load(`${priorDir}/h07a-rename-backend-verification.json`)],
  ['h07b-delete', load(`${priorDir}/h07b-delete-backend-verification.json`)],
  ['h07c-recovery', load(`${priorDir}/h07c-recovery-backend-verification.json`)],
  ['h07d-directory', load(`${priorDir}/h07d-directory-backend-verification.json`)],
  ['h07e-contract', load(`${priorDir}/h07e-contract-backend-verification.json`)],
  ['h07f-storage', load(`${ev}/h07f-storage-backend-verification.json`)],
  ['h07g7a-entry-identity-ports', load(ev + '/h07g7a-backend-verification.json')],
  ['h07g7b-tombstone-entry-id', baselines.h07g7b],
  ['h07g7c-service-project-file-methods', baselines.h07g7c],
];
function claimants(file) {
  return priorRounds
    .filter(([name, r]) => (r.this_round_files || []).includes(file) && r.source_hashes && file in r.source_hashes)
    .map(([name]) => name);
}
const attribution = (list) =>
  list.map((f) => {
    const found = claimants(f);
    return { file: f, attributed_to: found.length ? found.join(', ') : 'UNATTRIBUTED' };
  });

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
  vs_h07g7c: record(backendNow, baselines.h07g7c, declaredBackend, `h07g7c-service-project-file-methods (${baselines.h07g7c.source_count} files)`),
  vs_h07g7b: record(backendNow, baselines.h07g7b, declaredBackend, `h07g7b-tombstone-entry-id (${baselines.h07g7b.source_count} files)`),
  vs_h02d: record(backendNow, baselines.h02d, declaredBackend, `h02d-icon-bytes (${baselines.h02d.source_count} files)`),
};
const frontend = {
  vs_h07g7c: record(frontendNow, baselines.h07g7cFront, declaredFrontend, `h07g7c-service-project-file-methods (${baselines.h07g7cFront.source_count} files)`),
  vs_h02d: record(frontendNow, baselines.h02dFront, declaredFrontend, `h02d-icon-bytes (${baselines.h02dFront.source_count} files)`),
};

// The three code files are only half of the claim; the exact mtimes are on disk and are re-read here rather
// than retyped, so a record that says "these three files" can be checked against the files themselves.
const mtimes = {};
for (const rel of declaredBackend) {
  const abs = path.join(root, rel.replace(/\\/g, path.sep));
  mtimes[rel] = fs.existsSync(abs) ? fs.statSync(abs).mtime.toISOString() : 'MISSING';
}

const hk = () => new Date().toLocaleString('sv-SE', { timeZone: 'Asia/Hong_Kong' }).replace('T', ' ');
const common = {
  timestamp: hk(),
  timezone: 'Asia/Hong_Kong',
  round: 'h07g7d',
  scope: 'H07 slice seven: contract precondition 6, the eight project-file HTTP endpoints in a new routes_project_files.go registered by one added line in newRouter, quoted-64-hex If-Match/ETag, Cache-Control on all four reads, reused in the three write bodies, 410 emitted through the existing DomainError branch with no new switch case',
  code_landing: Object.entries(mtimes).map(([f, t]) => `${f} ${t}`).join(' / '),
  gate_window: 'command gates: the ledger h07g7d-gates-summary.txt lists each row with its own capture time; this record is written after the Go gates and before the documentation-truth gate runs against the synced documents.',
  gates_replayed_for_this_record: false,
  key_style: 'path.relative against the repository root (backslashes on this machine); identical to the baselines',
  hash_form: 'SHA-256 over the file bytes, uppercase hex',
  field_semantics: 'vs_h07g7c is the previous-round view: it must show exactly this round\'s three files. vs_h02d is the long-range view: files that are not this round\'s are attributed by name to the earlier round record that declared them AND holds their hash.',
  this_round_files: declaredBackend,
};

const backendRecord = {
  ...common,
  passed: backend.vs_h07g7c.not_declared_by_this_round.length === 0 && backend.vs_h07g7c.declared_not_in_delta.length === 0,
  selection_rule: 'every regular file under modules/resourcefs, third_party/regexp2, apps/server, pruning node_modules/dist/.git/.vite/coverage/.turbo/.next/build',
  source_count: Object.keys(backendNow).length,
  source_hashes: backendNow,
  fingerprints: backend,
};
const frontendRecord = {
  ...common,
  this_round_files: declaredFrontend,
  passed: frontend.vs_h07g7c.not_declared_by_this_round.length === 0 && frontend.vs_h07g7c.now_count === frontend.vs_h07g7c.baseline_count,
  selection_rule: 'every regular file under apps/web3 relative to apps/web3, pruning the same directories and *.tsbuildinfo',
  source_count: Object.keys(frontendNow).length,
  source_hashes: frontendNow,
  fingerprints: frontend,
};

fs.writeFileSync(path.join(root, ev, 'h07g7d-backend-verification.json'), JSON.stringify(backendRecord, null, 2) + '\n');
fs.writeFileSync(path.join(root, ev, 'h07g7d-frontend-verification.json'), JSON.stringify(frontendRecord, null, 2) + '\n');
console.log(JSON.stringify({
  backend_counts: { now: backend.vs_h07g7c.now_count, h07g7c: backend.vs_h07g7c.baseline_count, h07g7b: backend.vs_h07g7b.baseline_count, h02d: backend.vs_h02d.baseline_count },
  vs_h07g7c: {
    added: backend.vs_h07g7c.added,
    changed: backend.vs_h07g7c.changed,
    removed: backend.vs_h07g7c.removed,
    unchanged: backend.vs_h07g7c.unchanged,
    added_list: backend.vs_h07g7c.added_list,
    changed_list: backend.vs_h07g7c.changed_list,
    not_declared: backend.vs_h07g7c.not_declared_by_this_round.length,
    declared_not_in_delta: backend.vs_h07g7c.declared_not_in_delta.length,
  },
  vs_h07g7b: { added: backend.vs_h07g7b.added, changed: backend.vs_h07g7b.changed, not_declared: backend.vs_h07g7b.not_declared_by_this_round.length },
  vs_h02d: {
    added: backend.vs_h02d.added,
    changed: backend.vs_h02d.changed,
    removed: backend.vs_h02d.removed,
    unchanged: backend.vs_h02d.unchanged,
    not_declared: backend.vs_h02d.not_declared_by_this_round.length,
    unattributed: backend.vs_h02d.unattributed,
    unattributed_list: backend.vs_h02d.leftover_attribution.filter((a) => a.attributed_to === 'UNATTRIBUTED').map((a) => a.file),
  },
  frontend: {
    now: frontend.vs_h07g7c.now_count,
    baseline: frontend.vs_h07g7c.baseline_count,
    changed: frontend.vs_h07g7c.changed,
    added: frontend.vs_h07g7c.added,
    removed: frontend.vs_h07g7c.removed,
    not_declared: frontend.vs_h07g7c.not_declared_by_this_round.length,
    vs_h02d_changed: frontend.vs_h02d.changed,
    vs_h02d_added: frontend.vs_h02d.added,
    vs_h02d_removed: frontend.vs_h02d.removed,
  },
  backend_passed: backendRecord.passed,
  frontend_passed: frontendRecord.passed,
}, null, 1));

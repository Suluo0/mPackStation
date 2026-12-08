// H07 slice seven (contract 前置第 6 条 · the eight HTTP endpoints): the gate battery.
//
// Every gate is a real command whose stdout+stderr is written to its own log in this directory, followed by
// an `exit=N` line alone on its last line, so the ledger can re-derive each row from the disk instead of
// retyping it. Nothing here is a claim about a command that was not run.
//
//   cd /d/workIn/mPackStation && node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7d-gates.mjs
//
// Two deliberate absences, inherited: the documentation-truth gate is NOT part of this battery (the document
// chain is still being written while these commands run; it gets its own log afterwards), and `-race` is NOT
// run — cgo needs gcc and this machine has none, so this round claims no concurrency evidence.
//
// One addition over the previous slice's battery. This round's whole claim is that eight addresses now
// answer, so a passing suite must be shown to depend on the one line that makes that true. `redCopy` removes
// this round's route file from a temp copy; `unregisteredCopy` keeps the file and removes only the
// `registerProjectFileRoutes(mux, app)` call from httpapi.go in a temp copy. The second one is the
// falsification: the tests still compile, and the fallback envelope answers 404 for eight of the ten cases.
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import { spawnSync } from 'node:child_process';

const root = process.cwd();
const ev = path.join(root, 'docs/active/tests/evidence/resourcefs-2026-10-11');
const httpapi = 'mpackstation/internal/httpapi';

// The Go files this round's own edits are responsible for. gofmt runs over exactly these: the package has
// three unformatted files that predate this round (service/import_identity_test.go,
// service/import_manifest_test.go, service/launcher/launcher.go) and this slice does not claim to have
// fixed, or to be blame for, anything outside its own file list.
const goFiles = [
  'apps/server/internal/httpapi/routes_project_files.go',
  'apps/server/internal/httpapi/routes_project_files_test.go',
  'apps/server/internal/httpapi/httpapi.go',
];

const results = [];
function run(name, log, cwd, cmd, args, env) {
  const t0 = Date.now();
  const r = spawnSync(cmd, args, {
    cwd: path.join(root, cwd),
    encoding: 'utf8',
    maxBuffer: 1 << 28,
    env: env ? { ...process.env, ...env } : process.env,
  });
  const out = `${r.stdout ?? ''}${r.stderr ?? ''}${r.error ? `spawn error: ${r.error.message}\n` : ''}`;
  const code = r.status === null ? -1 : r.status;
  fs.writeFileSync(path.join(ev, log), `${out.replace(/\r/g, '')}\nexit=${code}\n`);
  results.push({ name, log, code, seconds: Number(((Date.now() - t0) / 1000).toFixed(1)) });
  console.log(`${code === 0 ? 'ok  ' : 'FAIL'} ${name} -> ${log} exit=${code} (${results.at(-1).seconds}s)`);
  return code;
}

const layout = ['apps/server', 'modules/resourcefs', 'third_party/regexp2'];
function tempCopy(slug) {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), `h07g7d-${slug}-`));
  for (const rel of layout) {
    fs.cpSync(path.join(root, rel), path.join(tmp, rel), {
      recursive: true,
      filter: (src) => !/[\\/](node_modules|dist|\.git)[\\/]/.test(src) && !src.endsWith('.test.db'),
    });
  }
  return tmp;
}

// A non-zero exit alone is not a red: a broken harness exits non-zero too. Each copy gate therefore states
// what its failure must consist of, and the row is only accepted when the failure has that shape.
function copyGate(name, slug, log, prepare, expect, describe) {
  let out = '';
  let code = -1;
  let tmp = '';
  try {
    tmp = tempCopy(slug);
    out += prepare(tmp);
    const r = spawnSync('go', ['test', './internal/httpapi/', '-run', 'TestProjectFile', '-count=1', '-v'], {
      cwd: path.join(tmp, 'apps/server'),
      encoding: 'utf8',
      maxBuffer: 1 << 28,
      env: { ...process.env, GOWORK: 'off' },
    });
    out += `${r.stdout ?? ''}${r.stderr ?? ''}`;
    code = r.status === null ? -1 : r.status;
  } catch (e) {
    out += `copy harness error: ${e.message}\n`;
  } finally {
    if (tmp) fs.rmSync(tmp, { recursive: true, force: true });
    out += `temp copy removed: ${tmp}\n`;
  }
  fs.writeFileSync(path.join(ev, log), `${out.replace(/\r/g, '')}\nexit=${code}\n`);
  const verdict = expect(out);
  const acceptable = code !== 0 && verdict.pass && !/copy harness error|spawn error/.test(out);
  results.push({ name, log, code, expected: acceptable ? 'nonzero' : undefined, ...verdict });
  console.log(`${acceptable ? 'ok  ' : 'FAIL'} ${name} -> ${log} exit=${code} ${describe(verdict)} acceptable_red=${acceptable}`);
}

// The test-first red, reproduced rather than remembered: the tree is copied into a temp directory, this
// round's implementation file is removed from the *copy*, and the transport cases are run there. The
// repository is never modified. This demonstrates that the eight endpoints have no handler without this
// round's file; it does not demonstrate the order my edits happened to land in.
copyGate(
  'test-first red reproduced in a temp copy',
  'routes-red',
  'h07g7d-routes-red.txt',
  (tmp) => {
    const impl = path.join(tmp, 'apps/server/internal/httpapi/routes_project_files.go');
    fs.rmSync(impl);
    return 'removed from the copy: apps/server/internal/httpapi/routes_project_files.go (repository untouched)\n';
  },
  (out) => {
    const undefinedCount = (out.match(/undefined:/g) ?? []).length;
    const compileFailure = /\[build failed\]/.test(out);
    return { undefinedCount, compileFailure, pass: compileFailure && undefinedCount > 0 };
  },
  (v) => `undefined-symbols=${v.undefinedCount} build_failed_reported=${v.compileFailure}`,
);

// The falsification gate. The route file stays, its symbols compile, and only the registration call is
// deleted — so if the suite still passed it would mean ten tests that never reach the addresses they name.
// What must happen instead is the fallback envelope answering 404 `not_found` for the unmounted addresses.
copyGate(
  'unregistered routes fail in a temp copy',
  'unregistered',
  'h07g7d-unregistered-copy.txt',
  (tmp) => {
    const file = path.join(tmp, 'apps/server/internal/httpapi/httpapi.go');
    const text = fs.readFileSync(file, 'utf8');
    const kept = text.split(/\r?\n/).filter((l) => !l.includes('registerProjectFileRoutes(mux, app)'));
    const removed = text.split(/\r?\n/).length - kept.length;
    if (removed !== 1) throw new Error(`expected to remove exactly 1 registration line from the copy, removed ${removed}`);
    fs.writeFileSync(file, `${kept.join('\n')}\n`);
    return 'removed from the copy: the single line registerProjectFileRoutes(mux, app) in httpapi.go (repository untouched)\n';
  },
  (out) => {
    const failures = (out.match(/^--- FAIL: /gm) ?? []).length;
    const passes = (out.match(/^--- PASS: /gm) ?? []).length;
    const notFound = (out.match(/"code":"not_found"/g) ?? []).length;
    // Ten cases run. Nine must fail: eight endpoints are unmounted, and the tenth is the positive control
    // that asks for an undefined sub-path and expects the same 404 from the fallback anyway.
    return { failures, passes, notFound, pass: failures >= 8 && notFound > 0 };
  },
  (v) => `FAIL=${v.failures} PASS=${v.passes} not_found_envelopes=${v.notFound}`,
);

run('httpapi focused regression (-run TestProjectFile, the eight endpoints)', 'h07g7d-httpapi-focus.txt', 'apps/server',
  'go', ['test', './internal/httpapi/', '-run', 'TestProjectFile', '-count=1', '-v']);
run('httpapi full-package regression, no cache', 'h07g7d-httpapi-full.txt', 'apps/server',
  'go', ['test', httpapi, '-count=1', '-p', '1']);
run('store full-package regression, no cache', 'h07g7d-store-full.txt', 'apps/server',
  'go', ['test', './internal/store/', '-count=1', '-p', '1']);
run('service full-package regression, no cache', 'h07g7d-service-full.txt', 'apps/server',
  'go', ['test', './internal/service/', '-count=1', '-p', '1']);
run('backend full regression, no cache (-p 1)', 'h07g7d-backend.txt', 'apps/server',
  'go', ['test', '-count=1', '-p', '1', './...']);
run('go build ./... (apps/server)', 'h07g7d-server-build.txt', 'apps/server', 'go', ['build', './...']);
run('go vet ./... (apps/server)', 'h07g7d-server-vet.txt', 'apps/server', 'go', ['vet', './...']);
run('gofmt -l over the three Go files this round touched', 'h07g7d-gofmt.txt', '.', 'gofmt', ['-l', ...goFiles]);
run('resourcefs module tests (GOWORK=off)', 'h07g7d-module-tests.txt', 'modules/resourcefs',
  'go', ['test', './...', '-count=1'], { GOWORK: 'off' });
run('resourcefs module vet (GOWORK=off)', 'h07g7d-module-vet.txt', 'modules/resourcefs',
  'go', ['vet', './...'], { GOWORK: 'off' });
run('go mod verify (apps/server)', 'h07g7d-server-modverify.txt', 'apps/server', 'go', ['mod', 'verify']);
run('go mod verify (modules/resourcefs)', 'h07g7d-module-modverify.txt', 'modules/resourcefs', 'go', ['mod', 'verify']);
run('regexp2 native tests', 'h07g7d-native.txt', 'third_party/regexp2', 'go', ['test', './...', '-count=1']);
run('regexp2 native vet', 'h07g7d-native-vet.txt', 'third_party/regexp2', 'go', ['vet', './...']);

const web3tests = fs.readdirSync(path.join(root, 'apps/web3/tests')).filter((f) => f.endsWith('.test.mjs')).sort();
run('web3 contract suite (node --test, explicit file list)', 'h07g7d-web3-suite.txt', 'apps/web3',
  process.execPath, ['--test', ...web3tests.map((f) => path.join('tests', f))]);
run('web3 typecheck (tsc --noEmit)', 'h07g7d-web3-tsc.txt', 'apps/web3',
  process.execPath, ['node_modules/typescript/bin/tsc', '--noEmit']);
// The package's build script is `tsc -b && vite build`. Both halves are run here through node's own bin
// scripts rather than the npm script: a .cmd shim cannot be spawned without a shell on Windows, and adding
// a shell would hide which of the two programs failed. Same programs, same flags, recorded separately.
run('web3 build typecheck (tsc -b)', 'h07g7d-web3-tsc-build.txt', 'apps/web3',
  process.execPath, ['node_modules/typescript/bin/tsc', '-b']);
run('web3 production build (vite build)', 'h07g7d-web3-build.txt', 'apps/web3',
  process.execPath, ['node_modules/vite/bin/vite.js', 'build']);

function snapshot(name, log, text) {
  fs.writeFileSync(path.join(ev, log), text.replace(/\r/g, ''));
  results.push({ name, log, code: 0, snapshot: true });
  console.log(`snap ${name} -> ${log}`);
}

const wt = spawnSync('git', ['status', '--porcelain', '-uall'], { cwd: root, encoding: 'utf8', maxBuffer: 1 << 28 });
const wtLines = (wt.stdout ?? '').replace(/\r/g, '').split('\n').filter((l) => l !== '');
const staged = spawnSync('git', ['diff', '--cached', '--name-only'], { cwd: root, encoding: 'utf8' });
const head = spawnSync('git', ['rev-parse', 'HEAD'], { cwd: root, encoding: 'utf8' }).stdout.trim();
const branch = spawnSync('git', ['rev-parse', '--abbrev-ref', 'HEAD'], { cwd: root, encoding: 'utf8' }).stdout.trim();
snapshot('worktree discipline snapshot', 'h07g7d-worktree.txt',
  `branch=${branch}\nhead=${head}\nporcelain_uall=${wtLines.length}\nstaged=${(staged.stdout ?? '').split('\n').filter((l) => l !== '').length}\nexit=0\n`);

const migDir = path.join(root, 'apps/server/internal/store/migrations');
const mig = fs.readdirSync(migDir).filter((f) => f.endsWith('.sql')).sort();
const numbers = mig.map((f) => Number(f.slice(0, 4)));
const gaps = [];
for (let i = 1; i <= numbers.at(-1); i += 1) if (!numbers.includes(i)) gaps.push(i);
const constant = fs.readFileSync(path.join(root, 'apps/server/internal/store/store.go'), 'utf8').replace(/\r/g, '')
  .split('\n').map((l, i) => [i + 1, l]).find(([, l]) => /^const CurrentSchemaVersion = \d+$/.test(l.trim()));
if (!constant) throw new Error('the CurrentSchemaVersion constant line was not found in store.go; the snapshot would have no number to report');
snapshot('migration continuity snapshot', 'h07g7d-migration-continuity.txt',
  `migration_files=${mig.length} first=${mig[0]} last=${mig.at(-1)} highest_number=${numbers.at(-1)} gaps=[${gaps.join(',')}] ` +
  `constant_decl_line=${constant[0]} const=${constant[1].replace(/\D/g, '')} files_equal_to_numbers=${numbers.every((n, i) => n === i + 1)} ` +
  `this_round_added_migrations=0\nexit=0\n`);

const dbDir = process.env.MPACK_SHARED_DATA_DIR || '';
let dbStat = `shared_data_dir=${dbDir} present=no (MPACK_SHARED_DATA_DIR was not set; the battery never guesses a path)\n`;
try {
  const f = fs.statSync(path.join(dbDir, 'mpackstation.db'));
  const w = fs.statSync(path.join(dbDir, 'mpackstation.db-wal'));
  dbStat = `shared_data_dir=${dbDir} present=yes file=mpackstation.db size_bytes=${f.size} mtime_utc=${f.mtime.toISOString()} ` +
    `wal_size_bytes=${w.size} wal_mtime_utc=${w.mtime.toISOString()} opened=no migrated=no written=no (stat only; this round never opened this database)\n`;
} catch (e) {
  dbStat += `stat error: ${e.message}\n`;
}
snapshot('shared development database, stat only', 'h07g7d-shared-db-stat.txt', `${dbStat}exit=0\n`);

const failing = results.filter((r) => !r.snapshot && r.code !== 0 && r.expected !== 'nonzero');
const snaps = results.filter((r) => r.snapshot).length;
console.log(`\nbattery rows=${results.length} command=${results.length - snaps} snapshot=${snaps} unexpected_failures=${failing.length}`);
fs.writeFileSync(path.join(ev, 'h07g7d-battery-console.txt'),
  `${results.map((r) => `${r.name}\t${r.log}\texit=${r.code}${r.expected ? ' expected=' + r.expected : ''}`).join('\n')}\n\nunexpected_failures=${failing.length}\n`);
process.exit(failing.length ? 1 : 0);

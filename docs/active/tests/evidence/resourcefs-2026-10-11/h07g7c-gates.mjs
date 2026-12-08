// H07 slice seven (contract 前置第 5 条 · service eight methods): the gate battery.
//
// Every gate is a real command whose stdout+stderr is written to its own log in this directory, followed
// by an `exit=N` line alone on its last line, so the ledger can re-derive each row from the disk instead
// of retyping it. Nothing here is a claim about a command that was not run.
//
//   cd /d/workIn/mPackStation && node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7c-gates.mjs
//
// Two deliberate absences: the documentation-truth gate is NOT part of this battery (the document chain
// is still being written while these commands run; it gets its own log afterwards), and `-race` is NOT
// run — cgo needs gcc and this machine has none, so this round claims no concurrency evidence.
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import { spawnSync } from 'node:child_process';

const root = process.cwd();
const ev = path.join(root, 'docs/active/tests/evidence/resourcefs-2026-10-11');
const svc = 'mpackstation/internal/service';

const goFiles = [
  'apps/server/internal/service/project_file_service.go',
  'apps/server/internal/service/project_file_service_test.go',
  'apps/server/internal/store/project_file_service_ports_test.go',
  'apps/server/internal/store/project_file_identity.go',
  'apps/server/internal/store/project_file_journal.go',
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

// The test-first red, reproduced rather than remembered: the tree is copied into a temp directory, the
// implementation file is removed from the *copy*, and the contract cases are run there. The repository is
// never modified. This demonstrates that the eight service behaviours have no implementation without this
// round's file; it does not demonstrate the order my edits happened to land in.
function redCopy() {
  const log = 'h07g7c-service-red.txt';
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'h07g7c-red-'));
  const layout = ['apps/server', 'modules/resourcefs', 'third_party/regexp2'];
  let out = '';
  let code = -1;
  try {
    for (const rel of layout) {
      fs.cpSync(path.join(root, rel), path.join(tmp, rel), {
        recursive: true,
        filter: (src) => !/[\\/](node_modules|dist|\.git)[\\/]/.test(src) && !src.endsWith('.test.db'),
      });
    }
    const impl = path.join(tmp, 'apps/server/internal/service/project_file_service.go');
    fs.rmSync(impl);
    out += `removed from the copy: apps/server/internal/service/project_file_service.go (repository untouched)\n`;
    const r = spawnSync('go', ['test', './internal/service/', '-run', 'ProjectFile', '-count=1'], {
      cwd: path.join(tmp, 'apps/server'),
      encoding: 'utf8',
      maxBuffer: 1 << 28,
      env: { ...process.env, GOWORK: 'off' },
    });
    out += `${r.stdout ?? ''}${r.stderr ?? ''}`;
    code = r.status === null ? -1 : r.status;
  } catch (e) {
    out += `red-copy harness error: ${e.message}\n`;
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
    out += `temp copy removed: ${tmp}\n`;
  }
  fs.writeFileSync(path.join(ev, log), `${out.replace(/\r/g, '')}\nexit=${code}\n`);
  // A non-zero exit alone is not a red: a broken harness exits non-zero too. The red has to be the Go
  // compiler reporting that the contract cases reference symbols this round's file owns.
  const undefinedCount = (out.match(/undefined:/g) ?? []).length;
  const compileFailure = /\[build failed\]/.test(out) && undefinedCount > 0;
  const acceptable = code !== 0 && compileFailure && !/red-copy harness error|spawn error/.test(out);
  results.push({ name: 'test-first red reproduced in a temp copy', log, code, expected: acceptable ? 'nonzero' : undefined, undefinedCount, compileFailure });
  console.log(`${acceptable ? 'ok  ' : 'FAIL'} red reproduced -> ${log} exit=${code} undefined-symbols=${undefinedCount} build_failed_reported=${compileFailure}`);
}

redCopy();

run('store focused regression (5 service-support ports)', 'h07g7c-store-focus.txt', 'apps/server',
  'go', ['test', './internal/store/', '-run', 'EntryLookupReportsSizeAlongsideRevision|ChangeSequenceReaderReportsCreatedAt|UnfinishedPathsOn|DirectoryByOriginReadsTheRowAKeyAlreadyProduced', '-count=1', '-v']);
run('service focused regression (-run ProjectFile, whole family)', 'h07g7c-service-focus.txt', 'apps/server',
  'go', ['test', './internal/service/', '-run', 'ProjectFile', '-count=1', '-v']);
run('store full-package regression, no cache', 'h07g7c-store-full.txt', 'apps/server',
  'go', ['test', './internal/store/', '-count=1', '-p', '1']);
run('service full-package regression, no cache', 'h07g7c-service-full.txt', 'apps/server',
  'go', ['test', svc, '-count=1', '-p', '1']);
run('httpapi full-package regression, no cache', 'h07g7c-httpapi-full.txt', 'apps/server',
  'go', ['test', './internal/httpapi/', '-count=1', '-p', '1']);
run('backend full regression, no cache (-p 1)', 'h07g7c-backend.txt', 'apps/server',
  'go', ['test', '-count=1', '-p', '1', './...']);
run('go build ./... (apps/server)', 'h07g7c-server-build.txt', 'apps/server', 'go', ['build', './...']);
run('go vet ./... (apps/server)', 'h07g7c-server-vet.txt', 'apps/server', 'go', ['vet', './...']);
run('gofmt -l over the five Go files this round touched', 'h07g7c-gofmt.txt', '.', 'gofmt', ['-l', ...goFiles]);
run('resourcefs module tests (GOWORK=off)', 'h07g7c-module-tests.txt', 'modules/resourcefs',
  'go', ['test', './...', '-count=1'], { GOWORK: 'off' });
run('resourcefs module vet (GOWORK=off)', 'h07g7c-module-vet.txt', 'modules/resourcefs',
  'go', ['vet', './...'], { GOWORK: 'off' });
run('go mod verify (apps/server)', 'h07g7c-server-modverify.txt', 'apps/server', 'go', ['mod', 'verify']);
run('go mod verify (modules/resourcefs)', 'h07g7c-module-modverify.txt', 'modules/resourcefs', 'go', ['mod', 'verify']);
run('regexp2 native tests', 'h07g7c-native.txt', 'third_party/regexp2', 'go', ['test', './...', '-count=1']);
run('regexp2 native vet', 'h07g7c-native-vet.txt', 'third_party/regexp2', 'go', ['vet', './...']);

const web3tests = fs.readdirSync(path.join(root, 'apps/web3/tests')).filter((f) => f.endsWith('.test.mjs')).sort();
run('web3 contract suite (node --test, explicit file list)', 'h07g7c-web3-suite.txt', 'apps/web3',
  process.execPath, ['--test', ...web3tests.map((f) => path.join('tests', f))]);
run('web3 typecheck (tsc --noEmit)', 'h07g7c-web3-tsc.txt', 'apps/web3',
  process.execPath, ['node_modules/typescript/bin/tsc', '--noEmit']);
// The package's build script is `tsc -b && vite build`. Both halves are run here through node's own bin
// scripts rather than the npm script: a .cmd shim cannot be spawned without a shell on Windows, and adding
// a shell would hide which of the two programs failed. Same programs, same flags, recorded separately.
run('web3 build typecheck (tsc -b)', 'h07g7c-web3-tsc-build.txt', 'apps/web3',
  process.execPath, ['node_modules/typescript/bin/tsc', '-b']);
run('web3 production build (vite build)', 'h07g7c-web3-build.txt', 'apps/web3',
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
snapshot('worktree discipline snapshot', 'h07g7c-worktree.txt',
  `branch=${branch}\nhead=${head}\nporcelain_uall=${wtLines.length}\nstaged=${(staged.stdout ?? '').split('\n').filter((l) => l !== '').length}\nexit=0\n`);

const migDir = path.join(root, 'apps/server/internal/store/migrations');
const mig = fs.readdirSync(migDir).filter((f) => f.endsWith('.sql')).sort();
const numbers = mig.map((f) => Number(f.slice(0, 4)));
const gaps = [];
for (let i = 1; i <= numbers.at(-1); i += 1) if (!numbers.includes(i)) gaps.push(i);
const constant = fs.readFileSync(path.join(root, 'apps/server/internal/store/store.go'), 'utf8').replace(/\r/g, '')
  .split('\n').map((l, i) => [i + 1, l]).find(([, l]) => /^const CurrentSchemaVersion = \d+$/.test(l.trim()));
if (!constant) throw new Error('the CurrentSchemaVersion constant line was not found in store.go; the snapshot would have no number to report');
snapshot('migration continuity snapshot', 'h07g7c-migration-continuity.txt',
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
snapshot('shared development database, stat only', 'h07g7c-shared-db-stat.txt', `${dbStat}exit=0\n`);

const failing = results.filter((r) => !r.snapshot && r.code !== 0 && r.expected !== 'nonzero');
const snaps = results.filter((r) => r.snapshot).length;
console.log(`\nbattery rows=${results.length} command=${results.length - snaps} snapshot=${snaps} unexpected_failures=${failing.length}`);
fs.writeFileSync(path.join(ev, 'h07g7c-battery-console.txt'),
  `${results.map((r) => `${r.name}\t${r.log}\texit=${r.code}${r.expected ? ' expected=' + r.expected : ''}`).join('\n')}\n\nunexpected_failures=${failing.length}\n`);
process.exit(failing.length ? 1 : 0);

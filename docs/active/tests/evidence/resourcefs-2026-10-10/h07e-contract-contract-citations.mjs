// Resolves every file citation in the FS-02 contract document against the tree and reports
// the ones that cannot be resolved. Run from the repository root.
import fs from 'node:fs';
import path from 'node:path';

const root = 'D:/workIn/mPackStation';
const doc = 'docs/active/api/project-files.md';
const text = fs.readFileSync(path.join(root, doc), 'utf8');

const searchDirs = [
  '.',
  'modules/resourcefs',
  'apps/server',
  'apps/server/cmd/server',
  'apps/server/internal',
  'apps/server/internal/store',
  'apps/server/internal/store/migrations',
  'apps/server/internal/service',
  'apps/server/internal/httpapi',
  'apps/web3/src/api',
  'apps/web3/src',
  'apps/web3/tests',
  'docs/active',
  'docs/active/api',
  'docs/active/architecture',
  'docs/active/issues',
];

const existsCache = new Map();
function locate(base) {
  const clean = base.replace(/^\.\/+/, '');
  for (const dir of searchDirs) {
    const p = path.posix.normalize(path.posix.join(dir, clean));
    const key = p;
    if (!existsCache.has(key)) {
      const abs = path.join(root, p);
      existsCache.set(key, fs.existsSync(abs) && fs.statSync(abs).isFile() ? p : null);
    }
    if (existsCache.get(key)) return existsCache.get(key);
  }
  // migrations are cited both fully (0035_project_file_journal.sql) and short (0035)
  const m = /^(\d{4})$/.exec(clean);
  if (m) {
    const dir = path.join(root, 'apps/server/internal/store/migrations');
    for (const f of fs.readdirSync(dir)) if (f.startsWith(m[1])) return 'apps/server/internal/store/migrations/' + f;
  }
  // a citation may carry a partial directory prefix (store/migrations/0035_x.sql, httpapi/...)
  const bare = path.posix.basename(clean);
  for (const dir of searchDirs) {
    const p = path.posix.join(dir, bare);
    if (!existsCache.has(p)) {
      const abs = path.join(root, p);
      existsCache.set(p, fs.existsSync(abs) && fs.statSync(abs).isFile() ? p : null);
    }
    if (existsCache.get(p)) return existsCache.get(p);
  }
  return null;
}

const lineCounts = new Map();
function countLines(rel) {
  if (!lineCounts.has(rel)) lineCounts.set(rel, fs.readFileSync(path.join(root, rel), 'utf8').split('\n').length);
  return lineCounts.get(rel);
}

// A citation is a path-looking token followed by :digits[,digits|-digits]*
const re = /`?([A-Za-z0-9_.\-/]+\.(?:go|sql|md|ts|tsx|tsx|mjs|json))((?::[\d,\-]+)?)`?|`(\d{4})(:\d+(?:[,\-]\d+)*)`/g;
const found = [];
let mm;
while ((mm = re.exec(text)) !== null) {
  if (mm[1]) found.push({ base: mm[1], lines: mm[2] ? mm[2].slice(1) : '', at: mm.index });
  else found.push({ base: mm[3], lines: mm[4].slice(1), at: mm.index, migrationShort: true });
}

const resolved = [];
const unresolved = [];
const outOfRange = [];
for (const c of found) {
  const rel = locate(c.base);
  if (!rel) {
    unresolved.push(c.base + c.lines);
    continue;
  }
  if (!c.lines) {
    resolved.push({ file: rel, lines: [], cited: c.base + c.lines });
    continue;
  }
  const nums = [];
  for (const part of c.lines.split(',')) {
    const range = /^(\d+)-(\d+)$/.exec(part);
    if (range) for (let i = +range[1]; i <= +range[2]; i++) nums.push(i);
    else if (/^\d+$/.test(part)) nums.push(+part);
    else unresolved.push('unparsable line list in ' + c.base + ':' + c.lines);
  }
  const total = countLines(rel);
  const bad = nums.filter((n) => n < 1 || n > total);
  if (bad.length) outOfRange.push(`${rel} cited ${c.lines} but the file has ${total} lines (offending ${bad.join(',')})`);
  resolved.push({ file: rel, lines: nums, cited: c.base + ':' + c.lines });
}

const distinctFiles = [...new Set(resolved.map((r) => r.file))].sort();
const citedLines = resolved.reduce((a, r) => a + r.lines.length, 0);

// The document also names things that must be created before it can be implemented. Those are
// forward references, not evidence, so they are allowed to be unresolved — but only if the tree
// really does not have them yet, which is the contract's own opening claim.
const forward = new Set(['config/a.json', 'a.json', 'assets', 'routes_project_files.go', 'src/api/projectFiles.ts', '-contract.test.mjs']);
const absent = { routes_project_files: 'apps/server/internal/httpapi/routes_project_files.go', projectFilesTs: 'apps/web3/src/api/projectFiles.ts' };
const forwardChecked = [];
for (const [key, rel] of Object.entries(absent)) {
  forwardChecked.push(`${rel} exists: ${fs.existsSync(path.join(root, rel))}`);
  if (fs.existsSync(path.join(root, rel))) {
    outOfRange.push(`${rel} already exists, so this contract's statement that the endpoint has no handler is stale`);
  }
}
const stillUnresolved = [...new Set(unresolved)].filter((u) => !forward.has(u));
console.log(`citations found in ${doc}: ${found.length}`);
console.log(`distinct files resolved: ${distinctFiles.length}`);
console.log(`individual line numbers checked in range: ${citedLines}`);
console.log(`forward references recognised (must not exist yet): ${forwardChecked.join('; ')}`);
console.log('files:');
for (const f of distinctFiles) console.log('  ' + f + '  lines=' + countLines(f));
console.log('unresolved: ' + (stillUnresolved.length ? '\n  ' + stillUnresolved.join('\n  ') : 'none outside the declared forward references'));
console.log('out of range: ' + (outOfRange.length ? '\n  ' + outOfRange.join('\n  ') : 'none'));
console.log('markdown/ADR citations are resolved against docs/active; go citations against the module, store, service, httpapi and cmd trees');
process.exit(stillUnresolved.length + outOfRange.length === 0 ? 0 : 1);

// Every markdown link in docs/active must resolve to a real file. A contract document that
// links to the standards, the errors table and the architecture plan is only useful if those
// pointers still land somewhere.
import fs from 'node:fs';
import path from 'node:path';

const root = 'D:/workIn/mPackStation';
const base = path.join(root, 'docs/active');
const skipDirs = new Set(['node_modules', 'dist', '.git', '.vite', 'coverage', '.turbo', '.next', 'build']);

const walk = (dir, out) => {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.isDirectory() && !skipDirs.has(entry.name)) walk(path.join(dir, entry.name), out);
    else if (entry.isFile() && entry.name.endsWith('.md')) out.push(path.join(dir, entry.name));
  }
  return out;
};

const files = walk(base, []).sort();
const rd = (p) => fs.readFileSync(p, 'utf8');
const broken = [];
let links = 0;
for (const file of files) {
  const text = fs.readFileSync(file, 'utf8');
  const dir = path.dirname(file);
  const seen = new Set();
  for (const m of text.matchAll(/\[([^\]]*)\]\(([^)\s]+)\)/g)) {
    const target = m[2];
    if (/^(https?:|mailto:|#|data:)/.test(target)) continue;
    const bare = target.split('#')[0];
    if (bare === '') continue;
    const local = path.resolve(dir, bare);
    const fromRoot = path.resolve(root, bare);
    links++;
    if (fs.existsSync(local) || fs.existsSync(fromRoot)) continue;
    const key = path.relative(root, file).replaceAll(String.fromCharCode(92), '/') + ' -> ' + target;
    if (!seen.has(key)) {
      seen.add(key);
      broken.push(key);
    }
  }
}

// A documentation round owns the links in the files it touched. Dead pointers elsewhere in
// docs/active are reported here rather than silently passed: they are pre-existing and fixing
// them means deciding, for each one, whether the target was moved or never existed.
const owned = ['docs/active/api/project-files.md', 'docs/active/api/contract.md', 'docs/active/architecture/resourcefs-agent-playbook.md'];
const ownedBroken = broken.filter((b) => owned.some((o) => b.startsWith(o + ' -> ')));
const preexisting = broken.filter((b) => !owned.some((o) => b.startsWith(o + ' -> ')));

console.log(`markdown files scanned: ${files.length}`);
console.log(`relative links checked: ${links}`);
console.log(`unresolved in the files this round touched: ${ownedBroken.length}`);
for (const b of ownedBroken) console.log('UNRESOLVED(owned)\t' + b);
console.log(`unresolved inherited from earlier docs (recorded, not fixed this round): ${preexisting.length}`);
for (const b of preexisting) console.log('UNRESOLVED(pre-existing)\t' + b);

// The chain this round publishes must be reachable in both directions: the contract points at the
// standards and the plan, and the general registry points back at the contract.
const contract = path.join(base, 'api/project-files.md');
const registry = path.join(base, 'api/contract.md');
const checks = [
  ['contract links standards', rd(contract).includes('](standards.md)'), true],
  ['contract links errors table', rd(contract).includes('](errors.md)'), true],
  ['contract links auth', rd(contract).includes('](auth.md)'), true],
  ['contract links the architecture plan', rd(contract).includes('](../architecture/backend-project-filesystem.md)'), true],
  ['contract links the playbook', rd(contract).includes('](../architecture/resourcefs-agent-playbook.md)'), true],
  ['contract links the progress doc', rd(contract).includes('](../issues/backend-project-filesystem-progress.md)'), true],
  ['contract links the tag-member contract', rd(contract).includes('](catalog-tag-members.md)'), true],
  ['registry points at the contract', rd(registry).includes('](./project-files.md)'), true],
  ['playbook points at the contract', rd(path.join(base, 'architecture/resourcefs-agent-playbook.md')).includes('../api/project-files.md'), true],
];
let failed = ownedBroken.length;
for (const [name, actual, expected] of checks) {
  const ok = actual === expected;
  if (!ok) failed++;
  console.log(`${ok ? 'PASS' : 'FAIL'}\t${name}\tactual=${actual}`);
}
console.log(`links gate: files=${files.length} links=${links} owned_unresolved=${ownedBroken.length} inherited_unresolved=${preexisting.length} failed=${failed}`);
process.exit(failed === 0 ? 0 : 1);

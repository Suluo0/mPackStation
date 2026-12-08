// The contract is a forward declaration, so its own first acceptance condition is that none of
// what it names exists yet. This gate prints that state on its own lines instead of leaving a
// reader to find it inside the 156-assertion fact check.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

const root = 'D:/workIn/mPackStation';
const run = (cmd) => execFileSync('bash', ['-c', cmd], { cwd: root }).toString().trim();

const endpoints = [
  'GET /api/packs/{packId}/project-files',
  'GET /api/packs/{packId}/project-files/{entryId}',
  'GET /api/packs/{packId}/project-files/{entryId}/content',
  'POST /api/packs/{packId}/project-files',
  'PUT /api/packs/{packId}/project-files/{entryId}',
  'POST /api/packs/{packId}/project-files/{entryId}/move',
  'DELETE /api/packs/{packId}/project-files/{entryId}',
  'GET /api/packs/{packId}/project-files/changes',
];
const registered = run(
  "grep -rhoE --exclude=*_test.go '\"(GET|POST|PUT|PATCH|DELETE) /[^\"]*\"' apps/server/internal/httpapi --include=*.go | tr -d '\"' | sort -u"
);
const hits = endpoints.filter((e) => registered.split('\n').includes(e));

const rows = [
  ['contract endpoints declared', endpoints.length, endpoints.length],
  ['contract endpoints registered in httpapi', hits.length, 0],
  ['route patterns registered in total', registered.split('\n').length, 137],
  ['routes_project_files.go present', fs.existsSync(path.join(root, 'apps/server/internal/httpapi/routes_project_files.go')), false],
  ['routes mentioning project-file', registered.split('\n').filter((r) => r.includes('project-file')).length, 0],
  ['web3 modules mentioning project files', Number(run("grep -rl 'project-files\\|projectFiles' apps/web3/src | wc -l")), 0],
  ['src/api/projectFiles.ts present', fs.existsSync(path.join(root, 'apps/web3/src/api/projectFiles.ts')), false],
  ['host callers of the directory primitives', Number(run("grep -rn 'CreateDirectory\\|ListDirectory' apps/server --include=*.go | wc -l")), 0],
  ['migrations defining project_file_directories', Number(run("grep -rl 'project_file_directories' apps/server/internal/store/migrations | wc -l")), 0],
  ['migrations defining entry_id', Number(run("grep -rl 'entry_id' apps/server/internal/store/migrations | wc -l")), 0],
  ['CurrentSchemaVersion', run("grep -oE 'CurrentSchemaVersion[[:space:]]*=[[:space:]]*[0-9]+' apps/server/internal/store/store.go | grep -oE '[0-9]+'"), '42'],
  ['highest migration file number', run("ls apps/server/internal/store/migrations | grep -oE '^[0-9]{4}' | sort -n | tail -1"), '0042'],
];

let failed = 0;
for (const [name, actual, expected] of rows) {
  const ok = String(actual) === String(expected);
  if (!ok) failed++;
  console.log(`${ok ? 'PASS' : 'FAIL'}\t${name}\tactual=${actual}\tcontract-says=${expected}`);
}
for (const h of hits) console.log('ALREADY-REGISTERED\t' + h);
console.log(`absent gate: declared=${endpoints.length} failed=${failed}`);
process.exit(failed === 0 ? 0 : 1);

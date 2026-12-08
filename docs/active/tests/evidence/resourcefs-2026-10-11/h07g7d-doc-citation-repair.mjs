// H07 slice eight (contract precondition 6: the eight HTTP endpoints) shifted every line of
// apps/server/internal/httpapi/httpapi.go at or below 121 by exactly one, because registering the new route
// file adds one line to newRouter. Every live-document citation of the form httpapi.go:N or httpapi.go:N-M
// with N>=121 therefore now points one line away from what the sentence claims, and the one range that ends
// inside the function (104-121) has to grow rather than shift.
//
// This script rewrites those citations and prints, for every site, the old number, the new number and the
// text actually sitting on the new line — so a reader can see the shift is arithmetic and the target is
// still the sentence's own subject. It is a document-editing tool, not a gate: it asserts nothing and exits
// 0 whether or not it changed anything.
//
//   node docs/active/tests/evidence/resourcefs-2026-10-11/h07g7d-doc-citation-repair.mjs
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const read = (rel) => fs.readFileSync(path.join(root, rel), 'utf8');
const lines = (rel) => read(rel).split(/\r?\n/);

const TARGET = 'apps/server/internal/httpapi/httpapi.go';
const DOC = [
  'docs/active/api/project-files.md',
  'docs/active/architecture/resourcefs-agent-playbook.md',
  'docs/active/issues/backend-project-filesystem-progress.md',
  'docs/active/project-state/HANDOFF.md',
];
// One line was inserted at 120, so 121 and everything below it moved down by one.
const SHIFT_FROM = 121;
const SHIFT_BY = 1;

const target = lines(TARGET);
const at = (n) => (target[n - 1] ?? '<past end>').trim().slice(0, 96);

let changed = 0;
const report = [];
for (const doc of DOC) {
  const text = read(doc);
  const next = text.replace(/httpapi\.go:(\d+)(?:-(\d+))?/g, (whole, aRaw, bRaw) => {
    const a = Number(aRaw);
    const b = bRaw === undefined ? null : Number(bRaw);
    // The one range whose start is above the insertion but whose end is the function's closing brace: the
    // brace itself moved, so the range grows by one instead of sliding.
    if (a === 104 && b === 121) { changed += 1; report.push(`${path.basename(doc)} ${whole} -> httpapi.go:104-122  at122=${at(122)}`); return 'httpapi.go:104-122'; }
    if (a >= SHIFT_FROM) {
      const na = a + SHIFT_BY;
      const nb = b === null ? null : Math.max(b + SHIFT_BY, na);
      changed += 1;
      report.push(`${path.basename(doc)} ${whole} -> httpapi.go:${na}${nb === null ? '' : `-${nb}`}  at${na}=${at(na)}`);
      return `httpapi.go:${na}${nb === null ? '' : `-${nb}`}`;
    }
    return whole;
  });
  if (next !== text) fs.writeFileSync(path.join(root, doc), next, 'utf8');
}
for (const r of report) console.log(r);
console.log(`citations_shifted=${changed} shift_by=${SHIFT_BY} inserted_at=120 target_lines_now=${target.length}`);
console.log(`verify newRouter_end=122:[${at(122)}] decodeJSON=151:[${at(151)}] queryLimit=169:[${at(169)}] parseIfMatch=182:[${at(182)}] domainerror=250:[${at(250)}] idem422=274:[${at(274)}] cancel408=287:[${at(287)}] ready503=332:[${at(332)}] maxbody=487:[${at(487)}]`);

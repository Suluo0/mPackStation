# M Pack Station compatibility snapshot

Base: github.com/dlclark/regexp2/v2 v2.8.4, commit
e8c451ca75d22a6862c1e9b9f8f03175d20fcdda. Local compatibility revision: mps1.
The server uses an explicit go.mod replace to this directory. This is a patched
snapshot, not an unchanged upstream release. Original LICENSE, ATTRIB, source,
tests and corpus are retained. UPSTREAM.json contains SHA-256 for all 2000
original files; PATCHES.diff records all changes to the four original files.

## Changes

- syntax/tree.go passes regex options into character case equivalence expansion.
- syntax/charclass.go filters case equivalents through non-unicode ECMAScript
  Canonicalize, preventing long s/Kelvin sign/uppercase sharp s false matches;
  ECMAScript dot excludes LF, CR, U+2028 and U+2029.
- syntax/parser.go treats a/e as ECMAScript identity escapes and preserves
  invalid non-unicode control escapes outside classes.
- runner.go uses non-unicode Canonicalize for backreferences, ASCII word
  boundaries without u, and the four JavaScript multiline line terminators.
- New syntax/ecma_canonical.go provides the case canonicalization helper; new
  ecma_mps_test.go checks the fixes and preservation of existing .NET modes.

The host recodes .NET anchor escapes as JavaScript identity escapes while
preserving upstream's extended-mode tests. It validates JavaScript group syntax, uses UTF-16 input and
patterns, normalizes queries with contextual lowercase, bounds backtracking,
and compares matches with an explicitly generated production frontend oracle.
This snapshot is not a claim of complete ECMAScript conformance beyond the
verified contract cases. Runtime matching never launches JavaScript processes.

## Maintenance

Run this module's complete tests/vet and the server/frontend contract gates after
changes. Keep original tests; do not weaken the JavaScript oracle to accept
different results. Review upstream changes and rebuild the source manifest and
patch when updating the pinned base. Advance the host RegexVersion for behavior
changes so existing pagination cursors cannot silently change meaning.

References: [upstream](https://github.com/dlclark/regexp2),
[ECMAScript regex semantics](https://tc39.es/ecma262/multipage/text-processing.html#sec-runtime-semantics-canonicalize).

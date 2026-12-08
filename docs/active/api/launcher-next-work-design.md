> 当前范围（2026-10-13）：主Agent审查已交付，以[最终审查](../architecture/architecture-root-audit-2026-10-13.md)及当前台账为准。后续修复暂不进行；下方实施授权/下一批安排及旧现状是历史或候选设计，不构成继续修复授权。

# Launcher lifecycle follow-up design (proposal)

This file records implementation proposals for review. It does not close R-05,
R-06, R-08, R-09, or R-11 and makes no unsupported-platform claim.

## R-11 residual: observer loss must not wait for process reap

The current managed scanner calls `cmd.Wait` before invoking `OnLost`. EOF or a
scanner error can therefore leave the persisted session marked `running` if the
CLI process itself remains alive or unreaped. The next change must report
observer loss as soon as the stream ends after a valid started result, while a
separate owned reaper continues to hold and wait the CLI process. It must not
kill the game or claim the process was reaped. Add a helper that emits `started`,
closes stdout, then remains alive: assert `lost` is observable before the helper
exits, then release/terminate it and prove the reaper finishes. Keep a separate
scan-error variant. Until those tests pass, R-11 is partial.

## R-05: bounded, owned download work

The inline `FuturesUnordered` change removes detached Tokio mirror tasks and
bounds active admissions, but Tokio filesystem calls can continue in
`spawn_blocking` after their async future is dropped. The HTTP cancellation
regression does not prove disk ownership. Before closure, disk work needs an
operation owner that survives caller-future cancellation:

1. The instance coordinator owns the instance lock. A download operation takes
   a target lock and a bounded disk-worker permit, and registers an operation
   token before opening its partial.
2. The operation token is part of the unique partial filename. A later attempt
   never reuses a path while an older worker may still own it.
3. A supervisor/registry retains the worker handle, cancellation signal, target
   lock, and permit until actual worker drain. Awaitable cancellation signals
   then joins; `Drop` signals the retained supervisor instead of dropping the
   last ownership record.
4. Network reads stay asynchronous and feed a bounded channel. The disk worker
   writes bounded chunks, checks cancellation between chunks, flushes, verifies
   size/hash, and cleans its own partial on rejection/cancel.
5. Verification and publication share a commit gate with cancellation. If
   cancellation wins before the gate, publish is refused. If verified publish
   wins first, the cache target may be retained, but the canceled install cannot
   emit `installed`.

The regression injects a barrier during disk write, cancels the outer download,
and proves the operation remains registered with its target/instance locks until
the worker drains; no newer operation touches its partial; the canceled path
does not report installed; and cleanup completes after the barrier releases.
This design does not move network waits or blocking writes onto a Tokio reactor.

Implementation note (second batch, 2026-10-13): `download::owned_io` is now
connected to `cache::download_file`: each source writes a token-unique partial,
flushes and verifies size/SHA-1, renames to a unique verified stage, and only a
verified mirror winner can pass the synchronous cancel/commit gate to publish
the authoritative target. `FuturesUnordered` owns mirror futures; cancellation
drops them into the long-lived supervisor, which retains the worker handle,
target permit, disk permit, and optional instance-lock owner until the blocking
writer is joined. A barrier regression proves a same-target operation cannot
enter before drain and that a later operation publishes its own bytes. Tests
also exercise end-to-end Range 206 suffix append, Range-ignored 200 replacement,
bad Content-Range rejection, mirror winner validation, and canceled mirror
drain. The shared `InstallContext` is propagated through vanilla install/repair,
loader installers, Java runtime downloads, mrpack mods, client/library/assets,
and blocking version JSON, natives, Forge/NeoForge installer, and mrpack override
write closures so a dropped coordinator does not release its OS lock while
those operations still run.

R-05 remains partial. The writer queue holds at most eight copied 64 KiB
messages (512 KiB per active writer); each active network producer also retains
one `reqwest::Bytes` response frame while it is split/sent, and the current
`bytes_stream` API does not impose a verified maximum frame size. Therefore this
is not a hard total-memory budget. Supervisor/stage cleanup reports non-NotFound
remove errors to tracing, but there is no durable cleanup journal yet; stale
scratch recovery belongs to R-08. Target locks are in-process only and key an
existing canonical parent plus filename (lowercased on Windows); reparse aliases,
network filesystems, case-sensitive Windows directories, and cross-process
target locking are not claimed as covered. InstallContext OS lock aliases are
also not claimed to be normalized across arbitrary filesystem aliases.

## R-06/R-08: archive plan and recoverable instance commit

One Rust install coordinator owns the instance lock from plan creation through
commit/recovery. Public install, repair, loader, and mrpack entry points call the
coordinator; only coordinator-internal unlocked functions may perform nested
work, so the same OS lock is never reacquired recursively.

The immutable plan records the canonical instance identity, request/source
identity, normalized target paths, expected size/hash where available, and
loader/runtime requirements. Before execution, mrpack parsing enforces a
manifest byte limit, entry-count limit, per-entry and total expanded-byte
budgets, path-length limits, duplicate normalized-name rejection, and rejection
of symlinks/special files. Entries are streamed through bounded readers; there
is no unbounded `read_to_end` on archive-controlled content.

All mutable output is first written under a same-volume transaction directory.
Every staged file is verified before any authoritative target is changed. A
durable journal records exact target, staged path, backup path, expected digest,
and transaction state. Commit uses same-volume rename where supported and keeps
rollback material until the journal is durably marked committed. Startup/repair
recovers an interrupted journal under the same instance lock before accepting a
new plan. User configuration outside the plan's exact target set is preserved.

Path validation must account for filesystem links and Windows reparse points,
not only lexical `..` checks. Canonicalization alone is not a race-proof check;
the implementation must use root-relative no-follow handles or an equivalent
platform-specific open/rename strategy, and state any unsupported filesystem
case explicitly.

Failure-injection tests interrupt after staging, after backup, during each
rename, and before journal commit. For each point they compare the exact prior
instance files and journal recovery result. Adversarial archives cover traversal,
absolute paths, symlink/reparse entries, duplicate normalized paths, too many
entries, oversized manifest, per-file and total expansion limits, and malformed
metadata. No version JSON or partial counts as `installed` before the complete
verified commit.

Implementation note (2026-12-08). Workbench installation copies the registered
artifact into a private file while rechecking SHA-256 and size. The kernel
plans the manifest and selected overrides from the same open archive. Before
unpacking it bounds ZIP index allocation, entry count, manifest bytes, per-file
expanded bytes and aggregate expansion. It rejects link and special entries,
destination links, normalized target collisions and missing download digests.
Overrides are staged and read to completion (including CRC) before renaming
any override target. Download stages verify SHA-1 and/or SHA-512 from the plan
and use all eligible download sources.

Resume scratch names bind the full target filename and source URL. Range
responses must describe the complete requested suffix and agree with its
length. HTTP 416 uses an existing prefix only when the server's total matches
and content verification can be performed. Reuse of existing cache contents
needs recorded size or a digest. The worker enforces the declared size and an
upper download limit while streaming.

The launcher stages managed files per instance before publishing. It records
both the incoming and previous digests, preserves originals until a durable
completion record exists, and rolls back interrupted publication under the
instance lock before list, launch, or install can proceed. Recovery refuses
a conflicting external edit. Verified download cache files may seed a fresh install.
Independent cross-platform capability testing and Unix handle-relative
filesystem operations remain pending.

## R-09: one source of Java requirements and one resolver

The install plan carries a typed `JavaRequirement` from trusted Minecraft
version metadata (`javaVersion.component` and `majorVersion`) and a separately
identified loader-installer requirement when the loader documents one. Runtime
selection is centralized for vanilla launch and Forge/NeoForge installer
execution. An explicit Java path goes through the same executable detection and
major-version check as automatic selection. Automatic selection chooses the
lowest compatible detected runtime and errors when none qualifies; it never
falls back to an incompatible highest runtime.

Do not infer modern runtime requirements from a partially parsed version
string. Known legacy releases can use a strict, tested compatibility table;
snapshots, prereleases, unknown identifiers, absent metadata, and new metadata
formats either use the official version record or fail closed with a useful
error. Inherited loader versions resolve their base Minecraft metadata first.

Tests cover legacy and modern release metadata, 1.20.4/1.20.5 transition,
snapshot/prerelease identifiers, missing or malformed requirement data, no
compatible local Java, explicit too-old Java, and matching Forge/NeoForge
installer requirements. The selected executable's detected major is recorded
in diagnostics without exposing credentials.

Implementation note (2026-12-08). Game launch and installer selection share a
typed requirement from the installed version profile, and the same resolver
validates an explicit executable or chooses the lowest compatible runtime.
Version catalogs and Java runtime manifests use bounded HTTPS responses.
Minecraft profiles are checked against their catalog digest and expected ID,
and Java manifests against size and digest. Loader API responses use the same
bounded metadata client. Forge and NeoForge installers require a checksum
from their original Maven repository.

Java probes and installers use owned child trees with deadlines and bounded
output. Windows creates each child suspended, confirms Job assignment, then
resumes its initial thread. Installer and managed game log readers cap
individual line allocations. The long-lived game stream can still be delayed by
descendants retaining inherited pipes, and whole-platform lifecycle acceptance
remains pending.

## Windows process-tree ownership proposal

The first implementation now uses a suspended `exec.Cmd` process, Job assignment,
unique-thread enumeration and checked resume. A Windows self-helper regression
is in the current source; the whole-platform/installer recovery acceptance still
needs separate evidence. The reviewed approach, avoiding replacement of Go's
CreateProcess/stdio plumbing, is to keep
`exec.Cmd`, request `CREATE_SUSPENDED`, assign the still-suspended process to its
Job, locate the initial thread with Toolhelp thread enumeration, and resume it
only after successful assignment. Any assignment/thread-lookup/resume failure
terminates the Job and synchronously waits for the launcher process before
returning. A Windows self-helper should spawn a child immediately on resume;
canceling the managed tree must leave neither helper nor child alive. This
requires an actual Windows run and failure-path evidence before claiming
complete process-tree ownership.

Source basis: [Microsoft process creation flags](https://learn.microsoft.com/en-us/windows/win32/procthread/process-creation-flags)
and [ResumeThread return semantics](https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-resumethread).

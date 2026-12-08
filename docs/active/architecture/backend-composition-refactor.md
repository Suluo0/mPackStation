> 当前范围（2026-10-13）：主Agent审查已交付，以[最终审查](architecture-root-audit-2026-10-13.md)及当前台账为准。后续修复暂不进行；下方实施授权/下一批安排及旧现状是历史或候选设计，不构成继续修复授权。

# Backend composition refactor: next-batch design

Status: **design only; next batch not implemented**. This note captures the
remaining B-08 streaming consumers and a proposed staging port for review. It is
not a change to the public architecture ledger or a claim that B-08 is closed.

## Current boundary evidence

The provider package now exposes `StreamingDownloader.DownloadTo` and
`DirectDownloadExecutor.DownloadTo`, which stream to a caller-owned writer and
return a `DownloadReceipt` containing URL, SHA-1, SHA-256, and size. Its
`DownloadResult.Content` and direct `Download` convenience adapter still
materialize bounded byte slices. Thus the streaming execution core exists, but
consumers still decide whether bytes remain in memory and when they become
durable.

The current `blobstore.Store.Put(io.Reader)` already creates a temporary file
under the store's own `tmp` directory, hashes while copying, syncs, and atomically
renames into the content-addressed `blobs/` path. It does not expose a staged
object handle, reserve/release a byte budget, accept a caller's verified
multi-digest receipt, or separate sealing from durable publication. It also has
no operation identity or cancellation ownership beyond the `io.Reader` itself.
`PublishMissingFile` safely publishes bytes without replacement, but its input
is `[]byte`, so it reintroduces whole-file memory use. These are the minimal
gaps; the next batch should extend the existing blobstore boundary, not create a
second object store or invent another temporary-directory convention.

## Proposed staging port for review

Keep the port domain-neutral and implemented by the existing blobstore. A
service supplies a bounded operation identity and expected/maximum size; the
provider writes to the returned writer. The port owns quota reservation and
temporary-file cleanup, while the service owns business validation and the
decision to commit.

```go
type StageRequest struct {
    OperationID string // bounded opaque identity for logs/cancellation ownership
    MaxBytes    int64
}

type StagedObject interface {
    io.Writer
    Seal(context.Context) (VerifiedReceipt, error)
    Open() (io.ReadCloser, error)
    Commit(context.Context, CommitTarget) (CommittedObject, error)
    Discard() error
}

type Staging interface {
    Reserve(context.Context, StageRequest) (StagedObject, error)
}
```

`VerifiedReceipt` should include measured size and SHA-1/SHA-256/SHA-512 (or
the algorithms actually required by the caller); optional expected digests are
validated during/at seal. A sealed object is immutable. `CommitTarget` names an
existing supported destination semantic (content-addressed blob or
no-replace file publication); it must not expose arbitrary paths to callers.
`Discard` is idempotent and releases both the staged file and reservation.
Commit consumes or transfers ownership exactly once. A failed commit leaves a
discardable staged object; it must never replace an existing destination whose
verified content differs.

The implementation should use the existing blobstore temp root and make the
following boundaries explicit:

* `Reserve` atomically accounts for both per-operation max bytes and an
  aggregate in-flight byte budget before accepting writes. A limited writer
  fails before writing beyond either limit and returns a typed budget error.
* The reservation remains held through download, digest verification, parsing
  that requires the staged bytes, and commit/discard. Cancellation/failure
  closes and removes the file and releases the reservation. A bounded cleanup
  path must also handle callers abandoning a handle; operation identity supports
  diagnostics and eventual stale-stage recovery, but must not imply a new
  persistent job database.
* `Seal` syncs/closes the writer, computes or finalizes all required digests,
  validates declared digest/size constraints, and returns an immutable receipt.
  It does not publish the object.
* `Commit` performs the existing store's atomic content-addressed publication
  or the existing no-replace file publication from the staged file/reader. The
  commit result identifies the durable object and measured receipt. Duplicate
  identical content remains safe; differing content is never overwritten.
* The operation ID is opaque, bounded, and not a tenant/account identity. The
  product remains a local single-user loopback service. No write token, account,
  or tenant boundary is implied.

The port should not know about provider URLs, pack/member identity, archive
parsing, SQL, or blobstore consumers. Providers should only write and return a
receipt. Application/service orchestration validates domain identity and
selects commit semantics. Storage owns temporary bytes, quota accounting, and
atomic publication. This avoids coupling provider to blobstore and avoids a
second staging subsystem.

## B-08 consumer migration and dependencies

| Consumer / current seam | Current byte-array behavior | Streaming migration and acceptance | Dependency / order |
|---|---|---|---|
| `service/import_service.go:fetchImportFile` | Platform `adapter.Download` or injected direct downloader returns `Content`; then path validation, SHA-1 verification, and instance-file write. Existing-file SHA-1 match is resumable success. | First end-to-end slice: reserve staging with operation identity and per-file maximum; stream provider/direct bytes; seal and compare declared SHA-1 and size; preserve existing destination/path rules; atomically publish only verified bytes; discard on retry, cancellation, or failure. Keep retries and error codes/behavior. Preserve the fixture's explicit URL policy and existing provider/direct semantics. | First consumer after the port is approved. Needs an instance-file no-replace/replace contract matching current import behavior; the staging implementation must not bypass `safeImportPath` or package-level import semantics. |
| `service/mods.go:addPackMod`, `UpdatePackMod` | Provider bytes are measured and extracted through `bytes.NewReader`; DB jar index/selection fields use measured SHA/size. | Stage and seal; reopen as reader/path for archive extraction; retain verified measured receipt for metadata; commit only after identity validation and transaction outcome semantics are defined. The package currently records `jar://` metadata, so confirm durable artifact ownership before choosing commit target. | After import slice; requires extraction to consume staged readers and a clear transaction-vs-file-commit recovery rule. |
| `service/vcs_manifest.go:prepareVCSManifest` | Downloaded archives feed validation/metadata planning; plan stores domain records, not an obvious durable raw-body field. | Stage, verify, parse from staged reader, retain only verified plan data, then discard once preparation is complete. Do not keep a staging handle across unbounded preview/apply lifetime unless operation ownership and expiry are explicit. | After staging and parser reader support; define exact preview/apply lifetime first. |
| `service/vcs_assets.go` | Direct downloader buffers bytes; validation checks SHA-1/SHA-256/SHA-512/size, then `PublishMissingFile` accepts bytes. | Stage, seal against all recorded hashes/size, then publish from the staged file with the existing no-replace semantics. Preserve identical-existing success and differing-existing failure. | Requires a staged-file overload/reader publication path within current blobstore; do not write to final cache before verification. |
| `service/mod_content_task.go:fetchModContentArchive` | Platform and direct fallback return bytes in `acquiredModArchive`; content parser consumes those bytes. | Return a bounded staged archive handle or reader plus receipt/location; ensure the async task owns cleanup through parse completion and cancellation. Avoid converting back to bytes in an adapter. | Later slice because the async task lifecycle and parser API both change. |
| `service/mod_archive_recovery.go:recoverModArchiveByHash` and `restoreRecoveredModArchive` | Exact SHA-1-selected file is downloaded to bytes, measured, then `PublishMissingFile` publishes bytes without replacement. | Stream to staging; validate exact selected SHA-1, optional SHA-256/SHA-512 and declared size; publish staged content without replacement; preserve existing-file byte verification and location/hash recovery assertions. | After blobstore no-replace staged-file publication; keep platform fixture policy explicitly injected. |

Suggested dependency sequence: (1) approve the staging port and aggregate
budget/ownership semantics; (2) extend existing blobstore to stage, seal,
discard, content-addressed commit, and no-replace file publication; (3) migrate
`fetchImportFile` as the first actual consumer with request/retry/resume/hash
assertions retained; (4) migrate mod add/update and VCS asset publication;
(5) migrate VCS manifest preparation and content-task parsing with lifecycle
ownership; (6) migrate recovery; (7) measure aggregate concurrent bytes and
verify cancellation, retries, cleanup, and recovery under bounded fixture
tests. Do not mark B-08 complete until all actual download consumers and
aggregate in-flight budgeting are covered.

## B-03: use-case-oriented domain boundaries

Split around actual use cases and their change reasons, not around file count.
The composition root owns infrastructure construction, URL policies, queue
construction, task-handler registration, and concrete adapters. HTTP owns
transport decoding/encoding and depends on application-facing service objects.
Use-case orchestration owns domain decisions and transaction ordering; narrow
read/commit ports expose only the facts and operations that use case needs.
Repository and system adapters own SQL and filesystem effects.

Candidate incremental boundaries with existing consumers:

* Catalog query/projection: pure catalog resolution, ordering, pinyin/display
  projection separated from SQL reads/writes. Keep one projection algorithm
  shared by full and incremental publication paths.
* Pack import/content: manifest identity and hash rules separated from download
  execution and storage publication; the import use case coordinates retries,
  verification, staging, and pack metadata.
* Project files: continue through the existing `resourcefs` module; service
  coordinates operations and HTTP maps the public contract rather than
  inventing another file owner.
* Run sessions: service owns replay-window DTO and ordering; HTTP owns SSE
  framing, resume IDs, and replay-gap events.

Each extraction must identify a real call site and retain observable behavior
through tests. Do not add unused interfaces or claim a layer is independent
because files moved packages.

## B-09: projection versus repository

The defect is specifically that `store/catalog_project_recipes` and
`catalog_query_projection` mix recipe presentation/relationship rules,
pinyin/sorting transformations, and SQL execution, while parser, projection,
and schema versions influence the same publish. The next design should make
the projection a pure deterministic function over an explicit input snapshot
and version tuple. It must not own a DB handle or execute SQL. Repository
adapters read the authoritative facts and versions and persist projection
records. Application/publish orchestration selects full or incremental work;
both paths call the same projection function and use the same version checks.

Dependencies are B-03's use-case/repository ports and F-10/F-11's source and
version authority. Acceptance should compare full and incremental projections
for equivalent inputs, test version changes explicitly, and separately test
SQL transaction/persistence behavior. Do not duplicate projection algorithms
or fold projection schema migration into provider/download staging work.

## Scope and verification

This document is the design handoff only. No next-batch production code is
implemented here. Existing focused backend verification and the unified
integration test/vet run are recorded in the evidence directory; this design
does not supersede those logs or authorize a new full-suite run. The first
implementation slice must preserve existing API/provider fixtures, retries,
hash checks, recovery behavior, and filesystem no-replace guarantees.

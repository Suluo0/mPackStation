# Launcher lifecycle contract (draft)

This contract describes the current Rust CLI and Go service boundary while the
launcher recovery work is in progress. It does not declare an OS/loader/account
combination supported without separate evidence.

## Workbench browser regression

Run `npm run build` and `npm run test:run-workbench` from `apps/web3`.
Set `MPACK_CHROME_PATH` to a Chromium executable if the browser is outside the
standard platform locations. The test serves the production bundle and
intercepts HTTP in Chromium. It runs without a listening service, developer
database, game, or private QA artifacts. It exercises both launch routes,
directory selection and pending states, historical log switching, interrupted
installation, recovered-session controls, onboarding actions and narrow layout.

## Supported entry points and evidence

| Entry point | Behavior | Evidence for this change |
| --- | --- | --- |
| Workbench offline launch | Normal and AI entries resolve the selected instance profile. The AI bridge currently supports Minecraft 1.21.1 with NeoForge 21.1.x. | Production UI fixtures, Windows process lifecycle fixtures and a [local workbench run with AE2](../tests/workbench-local-2026-12-12.md). |
| Fabric, Quilt, Forge and NeoForge | CLI setup and installation paths exist. Vendor metadata is fetched within a deadline and byte limit. Forge and NeoForge verify the vendor installer checksum before executing it. | Planner, Java selection and file verification regressions. Each loader/platform pairing requires its own end-to-end acceptance. |
| Java | A declared major version takes precedence. A default or explicitly chosen executable must meet that requirement. The fallback table is limited to known releases missing Java metadata. | Tests for pre-release metadata, missing metadata, incompatible Java and child deadlines. |
| Windows game session recovery | An owned process can be reclaimed and verified for force-close. Older sessions without proof require manual confirmation. | Windows child fixture with PID identity mismatch, verified recovery and process close. |
| Microsoft CLI credentials | Windows Credential Manager and macOS Keychain are configured. The optional CLI flow takes an owned registration via `MPACK_MICROSOFT_CLIENT_ID`. `auth status` and `auth logout` take a specific username. Offline operations need no credentials. | Platform build and pure local CLI tests. System credential and remote sign-in acceptance require an explicit fixture. Workbench launching remains offline. |

## Command and session ownership

The Rust executable owns one command invocation. Go owns that process only until
the command's result is known or the command is canceled. Before a launch is
reported as started, cancellation and timeout must stop the launcher and any
installer/download child processes it created, then reap them before returning.

For a managed launch, the CLI emits its existing successful `result` containing
`pid` and `managed: true` after the game process has started. That event ends the
Go launch task. The Rust CLI remains alive to forward game output and the final
`exit` event. Canceling or completing the Go task after `result` must not kill
the CLI or game. The session observer, rather than the task, owns this remaining
stream. A server restart may lose the live log stream. Windows launcher kernels
persist the PID and exact process creation identity from their owned game handle
before reporting a managed start. Go can reclaim a verified game after a restart
and uses the same verified OS handle when stopping it. If only historical output
is available, the run bar replays those lines and shows the verified game state.
Legacy or interrupted sessions without proof stay unknown until the operator
checks that the game has closed. Process observation never substitutes for a
recorded exit code.

Detached launch emits its existing `result` with `pid` and releases the CLI's
ownership immediately. A PID is evidence that a process was started, not proof
that Minecraft finished loading.

## JSON Lines events

Java selection distinguishes a missing runtime (`JavaNotFound`, 40), an
incompatible verified runtime (`JavaVersionIncompatible`, 41) and existing
executables whose version checks all failed (`JavaProbeFailed`, 42).
An explicit executable that fails its probe also returns the latter code.
These failures produce a single unsuccessful result before game launch.

The existing `type` values remain wire compatible:

- `phase`: progress during a command.
- `result`: command result. It is terminal for ordinary commands and the
  `started` handoff for managed launch.
- `action_required`: device-code authentication instructions. This intermediate
  event is not completed authentication and does not finish the command.
- `log`: one managed-game output line.
- `exit`: the managed game's actual exit code.

Consumers must tolerate unknown event fields and ignore non-JSON diagnostic
lines. The Go launch task completes on the managed-launch `result`; the session
observer continues reading until `exit`, an observed process failure, or loss of
the observer. A missing `exit` is not equivalent to a clean exit.

Session status writes use expected-state transitions. `starting -> running` is
the only path that records the started PID. If a fast `exit` has already made the
session terminal, a late running update is a no-op. An observer ending after a
valid started result without an `exit` changes `starting|running -> lost`, keeps
the known PID, and leaves `exit_code` empty. The same observer may later refine
`lost -> exited|failed` if it delivers the actual protocol exit; `lost` never
overwrites an observed terminal result. A managed `result` is accepted only
when it contains a positive PID and `managed: true`.

Go retains up to 16 KiB of stderr as diagnostics for one-shot commands. It
drains the terminal JSON independently from process reaping so fast exit cannot
hide a buffered result. Oversized stdout is a protocol failure and pre-result
cancellation or premature EOF ends the owned invocation. An error reading
managed process status after handoff ends the observer stream without an exit
proof or a second result.

To exercise the real Go/Rust boundary, build the Rust launcher and pass its
absolute path in `MPACK_TEST_LAUNCHER_BIN`. Run
`go test ./internal/service/launcher -run TestRealRustLauncherFixture` from
`apps/server`. The fixture uses a synthetic profile and a local script that
reports a Java version and exits with a controlled status.

## Instance ownership and session controls

Admission refuses installation or another launch while a session for the same
instance is starting, running, or still requires verification. This applies to
normal and AI-debug entry points, including differing usernames and payloads.
The launcher holds the instance filesystem lock while its managed game runs.

`POST /api/run-sessions/{id}/stop` requests a verified Windows session to end
and returns a session DTO. A later status read confirms process exit.
`POST /api/run-sessions/{id}/confirm-closed` releases an unverifiable legacy
session after the user confirms the game is closed. It never signals a process.
An unverified stop or inappropriate confirmation returns 409. An already
closed session can be returned unchanged on repeated requests. The optional
response fields `observing`, `canStop`, and `canConfirmClosed` describe the
available controls. Both actions accept an empty object and obtain identity
from the session ID, not from client-supplied process information.

On Windows the verified stop uses a dedicated process exit code (`0x4d505354`).
When the observer or the persisted exit proof reports that code, the session
has `status: "exited"`, keeps its raw exit code and includes `stoppedByUser: true`.
The workbench shows 已强制结束. A request alone is insufficient to infer that
result. A crash such as exit code 1 remains a failure. Older records without
proof of a deliberate stop are unchanged.

## Session replay and reconnect

The log endpoint keeps its `{lines}` field and adds `replayGap`, `earliestSeq`,
and `throughSeq`. Replay is bounded to the last 16 MiB and at most 10,000
records. `replayGap=true` means the requested `since` predates the earliest
returned record; the client must expose that earlier output is unavailable and
continue from `earliestSeq`. `throughSeq` is the replay snapshot watermark.
SSE subscribes before reading that bounded prefix, emits the replay through the
watermark, then drains newer sequence numbers. Sequence gaps caused by a slow
subscriber require replay from the last delivered sequence; they are not proof
that the session ended.

## Installation publication

An install coordinator owns the instance lock from planning through verification
and publication. Nested install/repair operations use internal unlocked helpers;
they must not reacquire the same OS lock. A version JSON, loader profile, or
downloaded partial is not an installed result. The `installed` result is emitted
only after all required files are complete and verified. Interrupted work stays
repairable and is not recorded by Go as a successful install.

An interrupted workbench installation blocks launch for that directory until
the operator resumes it. The recovery task is a separate, idempotent request
using the same directory, source and verified input fingerprint. Successful
recovery records one completed installation and clears same-input outstanding
operations. The native launcher stages managed files under the instance root,
flushes them before publication, and records both the previous and pending
file digests. On restart, the instance lock protects rollback of an interrupted
publication and cleanup after a recorded completion. Recovery refuses to
replace an external change or resume from a changed installation source. A launcher-owned version-isolated layout keeps mods, AI bridge and
the game working directory aligned. Existing imported root layouts remain usable.

The run panel can update the pack on an instance installed for that pack after
confirmation. The run target includes the most recent successful ready mrpack,
including verified reuse of an older artifact. Pending recovery takes precedence.
The installer records fingerprints for native KubeJS recipes and item tags it
created in the selected isolated profile. Removing an override from the next
build retires only an owned file whose current bytes still match. Pre-existing
identical files remain unowned. An external edit prevents replacement or
retirement. The pending journal covers backups, file removals and rollback.

For pinned NeoForge builds with pack files confined to separate content
directories, a clean installation records a digest of the runtime manifest.
The identity includes Minecraft, loader version, source policy, OS and CPU
architecture. Updating the pack checks all recorded assets, libraries, base
version files and the loader profile and jar against the previous receipt.
Legacy receipts, incomplete manifests, dirty staging directories, changed
inputs or missing files use the full install path. Retained files are checked
again before completion and never become rollback targets. Pack downloads and
overrides still go through the regular checks and staged publication.

Automatic selection checks the version manifest and requested profile before
using a source. An explicit mirror selection still limits the request to it.

Downloads write to identity-scoped partial files. A partial becomes the target
only after HTTP range semantics, expected size when available, and expected hash
when available have been checked. Racing sources are joined before their partial
files are removed; an invalid source cannot prevent a valid source from winning.

The current inline mirror futures remove detached network tasks, but pending
Tokio filesystem operations are a remaining ownership gap. Dropping a file
future does not prove its blocking work has drained; the
[Tokio 1.53.1 filesystem documentation](https://docs.rs/tokio/1.53.1/tokio/fs/index.html)
explains the background I/O behavior. The supervisor/worker/commit-gate proposal
is in [follow-up design](launcher-next-work-design.md), not a completed guarantee.

## Cancellation design still under review: blocking file operations

The current inline futures remove detached Tokio tasks, but Tokio filesystem
operations may already be running in `spawn_blocking` after their async future is
dropped. Dropping the file handle or JoinHandle is therefore not proof that a
partial has stopped changing. The HTTP-disconnect test proves network-side
cancellation only and does not close this disk-ownership gap; R-05 remains open.

The proposed closure keeps a per-instance operation registry alive independently
of the command future. Each operation receives a unique token used in its
partial-file name, and the registry retains its worker JoinHandle plus target and
instance-lock permits until the worker has drained. A caller that can await
cancellation sets the worker's cancellation signal and joins it. If the command
future itself is dropped, the registry/supervisor retains responsibility for
signaling cancellation, awaiting completion, and removing that operation's
partial before releasing its permits. A later operation cannot reuse or clean
the old token's partial.

Network reads remain asynchronous with bounded buffering; only bounded disk
chunks run in a blocking worker. Verification and publish are part of the owned
operation. Cancellation and rename use one commit gate: cancellation observed
before the gate prevents publish; once a verified operation has crossed the
gate, cache publication may finish, but the canceled command cannot report an
installed result. An injected barrier test must cancel while a disk chunk is
blocked, then verify worker drain, operation-specific cleanup, lock retention,
and the absence of a false installed result before R-05 can be closed.

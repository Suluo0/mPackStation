Launcher lifecycle evidence (2026-10-13)

This folder contains two evidence windows. The older README.txt/log names are retained as historical evidence; the 40-hex Git object value is explicitly labeled SHA-1 there. Current launcher source hashes are in source-sha256-lifecycle.txt (SHA-256 per file). Manifest SHA-256: 8eaca0b5c317f0f44d83b39918c37f4debb3c9b2cedd1d0067fc1705cd25df29.

Workspace baseline: e683b07db64bce838964451e31f8267a0db4f3db (all results were run against the shared, modified worktree, not a clean checkout). Captured on 2026-10-13; machine-local filesystem timestamps are retained on each raw log. Environment: Windows; Go 1.27.0; rustc/cargo 1.98.0; Node 24.19.0; npm 12.0.2.

Current launcher-specific commands and raw results:

- In launcherCore: `cargo test` — exit 0; 90 library tests passed, 1 keyring-dependent test ignored, 4 binary tests, 9 CLI tests, 3 lock tests, 11 platform tests, 10 protocol tests. Raw output: cargo-test-lifecycle.log.
- In launcherCore: `rustfmt --edition 2021 --config skip_children=true --check` over the listed launcher-owned Rust source/test files — exit 0; raw output is empty in rustfmt-launcher-owned-files.log.
- In launcherCore: `cargo fmt --check` — exit 1 because unrelated existing auth/loader/CLI files in the shared crate are not rustfmt-formatted. The complete diagnostic is retained in cargo-fmt-workspace.log; no broad formatting was applied.
- In apps/server: `go test ./internal/service/launcher -count=1 -v` — exit 0. Raw output: go-launcher-full-lifecycle.log. Shell-script protocol tests explicitly skip on Windows; the current Windows Job-tree regression and managed-process helper tests execute and pass.
- In apps/server: `go test ./internal/service/launcher -run '^TestStartProcessTreeAssignsJobBeforeDescendantCanSpawn$' -count=1 -v` — exit 0 on Windows; five suspended-start/job-bind/resume/cancel cycles killed the immediate child. Raw output: go-windows-job-tree-test.log.
- In apps/server: `go test ./internal/service -run '^TestRunSessionStatusTransitionsPreserveExitAndUnknownEvidence$' -count=1 -v` — exit 0. Raw output: go-run-session-lifecycle.log.
- In apps/server: `go test ./internal/service -count=1` — exit 0, raw output go-service-suite-lifecycle.log. This is the service package suite, not the whole Go repository.
- The parent agent's full-repository `go test ./...`, `go vet ./...`, full Cargo suite, web build and 189 frontend contract checks passed in the adjacent `../integration/` evidence window; see its README and raw logs.

Earlier failure evidence remains unchanged, including go-service-suite.log (provider fixture URL resolved to a local/private address in that earlier run). The later isolated service-package run passed; the two results are separate windows and neither is silently substituted for the other.

What this proves and does not prove:

- Managed launch accepts `started` only with a positive PID and `managed=true`; pre-start cancellation/timeout waits for the launcher reaper or says cleanup is unconfirmed. Tests cover fast exit before the late MarkRunning update, lost state preserving PID/null exit code, a later observed real exit refining lost, post-start observer EOF reporting lost rather than a fabricated exit, and task cancellation after started continuing the session stream.
- Windows process creation now starts suspended, assigns the Job before resuming the unique initial thread, and never enables KILL_ON_JOB_CLOSE. The Windows descendant cancellation test ran on Windows and passed.
- Frontend replay metadata and gap/lost labels, SSE reconnect sequence behavior, B-06 replay boundary/locking, and run-session HTTP metadata/404/Last-Event-ID are recorded in the corresponding web3 and earlier Go HTTP logs in this folder.
- R-05 remains partial: current HTTP race cancellation does not prove Tokio blocking filesystem work has drained. The supervised worker/operation registry design is in launcher-next-work-design.md; no disk-barrier fixture or implementation was completed.
- R-11 remains partial: OnLost is currently invoked after cmd.Wait. EOF or scanner failure while the CLI remains alive can delay persisted lost status. The required stream-end-before-reap regression is documented in launcher-next-work-design.md.
- R-06/R-08 archive budget, staged transaction/recovery, and R-09 authoritative Java requirement resolution are design-only in launcher-next-work-design.md. They are not implemented or closed. Authentication integration and real game/loader capability evidence remain outside this window.

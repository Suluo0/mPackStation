# Launcher second-batch evidence (2026-10-13)

This folder contains evidence for the R-11 observer-loss fix and an isolated R-05 disk-worker prototype. It does not claim R-05 closure: `download::owned_io` is not yet connected to cache download paths, multi-mirror winner publication, or an `Arc<DirectoryLock>` install context.

## R-11

- `r11-stream-end-before-reap-baseline.log` is the preserved failing regression before the scanner change.
- `r11-stream-end-before-reap-fixed.log` is the original targeted pass after the change.
- `go-launcher-package-r11.txt` and `.meta.txt` record the full launcher-package run, command, timestamps, and exit status. The package run passed; platform-dependent `/bin/sh` tests are skipped on Windows by their explicit fixture guard.
- The regression emits a valid started PID, closes stdout, remains alive behind a release marker, and proves `OnLost` fires before the helper exits. Existing before-start cancellation/reap and after-start cancellation/session-stream tests also passed in the package run.

## R-05 prototype only

- `rust-owned-io-prototype.txt` and `.meta.txt` contain the actual barrier-injected test run. It proves a dropped owner registers a reaper and retains the target permit until the blocked writer drains; the unique partial is removed and the target is not published.
- The prototype has a bounded four-worker permit and four-entry reaper queue. It has not yet been wired into downloads and cannot be used as product-path failure evidence.

`source-sha256.txt` records SHA-256 fingerprints for the exact launcher Go source, test, prototype source, and design note at evidence capture time. `environment.txt` records toolchain and OS versions. These files are evidence metadata, not a claim that the whole shared worktree was frozen.

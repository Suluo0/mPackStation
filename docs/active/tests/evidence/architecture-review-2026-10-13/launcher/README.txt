captured_utc=2026-10-13
git_head=e683b07db64bce838964451e31f8267a0db4f3db
launcher_scoped_diff_git_sha1=0de0f2e8d19da650e329b02500e646dab9e63495

Commands and result logs:
cargo test (launcherCore): exit_code=0; see cargo-test.log
go test ./internal/service/launcher -count=1: exit_code=0; see go-launcher-test.log
go test internal/service/run_session.go internal/service/run_session_test.go -count=1: exit_code=0; see go-run-session-test.log
go test ./internal/service/... -count=1: failed in TestVCSAssetExactRemoteInputAndEmptySelection because fixture provider URL resolves to local/private address; launcher package passed; see go-service-suite.log
Source hashes: source-sha256.txt
go test ./internal/httpapi -run TestRunSession(LogIncludesReplayMetadata|StreamSubscribesBeforeReplay)$ -count=1: exit_code=0; see go-run-session-httpapi-test.log

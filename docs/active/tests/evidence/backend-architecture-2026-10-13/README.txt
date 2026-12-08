Backend architecture evidence index

provider-test.log: go test ./internal/provider -count=1 (latest policy suite)
composition-task.log: go test ./internal/application/composition ./internal/task -count=1
composition-session-boundaries.log: composition/task/httpapi registration, run-session, 404, Last-Event-ID, AST boundary tests
all-direct-download-fixtures.log: service direct-download and archive-recovery fixtures with per-instance allow-private test executor
catalog-query-fixture.log: HTTP catalog query test with explicit environment evidence fixture
httpapi-boundary.log: independent PowerShell architecture gate
httpapi-boundary-test.log: recursive Go AST boundary test
go-test-all.log: earlier full-suite run before final fixture/interface repairs; retained as historical failure record, not final suite result
changed-files.txt: this agent's intended touched-file manifest; workspace also contains concurrent agent work

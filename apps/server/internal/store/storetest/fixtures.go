// Package storetest seeds and inspects isolated databases for integration
// tests. No application package imports these helpers in production.
package storetest

import (
	"context"
	"database/sql"
	"testing"
)

// Metric is a fixed count in a disposable database. Callers cannot inject SQL.
type Metric uint8

const (
	RunTargets Metric = iota
	BlockedConflicts
	BuildArtifacts
	BlobGrace
	JarIndex
	RetainedBlobErrors
	ReleasedIcons
	BlobLocations
	ParseRuns
	ArchiveRows
	MountedProjections
	Generations
)

var counts = [...]string{
	ArchiveRows:        "SELECT (SELECT count(*) FROM mod_content)+(SELECT count(*) FROM content_definitions)",
	MountedProjections: "SELECT (SELECT count(*) FROM catalog_query_entries)+(SELECT count(*) FROM catalog_query_terms)+(SELECT count(*) FROM catalog_icons)+(SELECT count(*) FROM catalog_entries)",
	Generations:        "SELECT count(*) FROM catalog_generations",
	RunTargets:         "SELECT COUNT(*) FROM pack_run_artifacts",
	BlockedConflicts:   "SELECT COUNT(*) FROM delivery_checks WHERE status='blocked' AND kind='conflict'",
	BuildArtifacts:     "SELECT COUNT(*) FROM artifacts",
	BlobGrace:          "SELECT COUNT(*) FROM blob_grace",
	JarIndex:           "SELECT COUNT(*) FROM jar_index",
	RetainedBlobErrors: "SELECT COUNT(*) FROM blob_grace WHERE attempts=1 AND last_error<>''",
	ReleasedIcons:      "SELECT COUNT(*) FROM released_icon_locations",
	BlobLocations:      "SELECT COUNT(*) FROM file_locations WHERE location LIKE 'blobs/%'",
	ParseRuns:          "SELECT COUNT(*) FROM mod_content_runs",
}

func RequireCount(t testing.TB, db *sql.DB, what Metric, want int) {
	t.Helper()
	var got int
	if err := db.QueryRowContext(t.Context(), counts[what]).Scan(&got); err != nil || got != want {
		t.Fatalf("%s: got %d, want %d, err=%v", counts[what], got, want, err)
	}
}

func exec(t testing.TB, db *sql.DB, statement string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), statement, args...); err != nil {
		t.Fatal(err)
	}
}

func ClearRunTarget(t testing.TB, db *sql.DB, pack string) {
	t.Helper()
	exec(t, db, "DELETE FROM pack_run_artifacts WHERE pack_id=?", pack)
}

func SeedJar(t testing.TB, db *sql.DB, sha1, sha256, path string, size int) {
	t.Helper()
	exec(t, db, "INSERT INTO jar_index(sha1,sha256,file_path,size_bytes,parsed_at) VALUES(?,?,?,?,1)", sha1, sha256, path, size)
}
func SeedFile(t testing.TB, db *sql.DB, id, sha1, sha256 string, size int) {
	t.Helper()
	exec(t, db, "INSERT INTO file_objects(id,sha1,sha256,size_bytes,created_at) VALUES(?,?,?,?,1)", id, sha1, sha256, size)
}
func SeedFileLocation(t testing.TB, db *sql.DB, id, path string) {
	t.Helper()
	exec(t, db, "INSERT INTO file_locations(file_id,location,availability,verified_at) VALUES(?,?,'available',1)", id, path)
}
func ReleaseIcon(t testing.TB, db *sql.DB, id string, at int64) {
	t.Helper()
	exec(t, db, "INSERT INTO released_icon_locations(file_id,location,released_at) SELECT file_id,location,? FROM file_locations WHERE file_id=?", at, id)
}
func SeedRemoteCache(t testing.TB, db *sql.DB, key, path, sha256 string, size int, stamp int64) {
	t.Helper()
	exec(t, db, "INSERT INTO remote_cache(cache_key,provider,payload_path,payload_sha256,size_bytes,fetched_at,ttl_seconds) VALUES(?,'modrinth',?,?,?,?,3600)", key, path, sha256, size, stamp)
}

func CurrentGeneration(t testing.TB, db *sql.DB, pack string) string {
	t.Helper()
	var generation string
	if err := db.QueryRowContext(t.Context(), "SELECT current_generation_id FROM packs WHERE id=?", pack).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	return generation
}

func RequireTermOwner(t testing.TB, db *sql.DB, pack, item, owner string) {
	t.Helper()
	var actual string
	if err := db.QueryRowContext(t.Context(), `SELECT COALESCE(q.term_owner,'')
 FROM catalog_query_entries q JOIN packs p ON p.id=q.pack_id AND q.generation_id=p.current_generation_id
 WHERE p.id=? AND q.registry='item' AND q.kind='item_model' AND q.resource_id=?`, pack, item).Scan(&actual); err != nil || actual != owner {
		t.Fatalf("owner for %s: got %q want %q, err=%v", item, actual, owner, err)
	}
}

// PublishedNameOrders streams the effective locale order including borrowed keys.
func PublishedNameOrders(ctx context.Context, db *sql.DB, pack, generation string) (*sql.Rows, error) {
	return db.QueryContext(ctx, `SELECT n.locale,n.kind,n.registry,n.name_order,n.base_order,q.resource_id
FROM catalog_query_entries q JOIN catalog_query_name_orders n
 ON n.pack_id=q.pack_id AND n.generation_id=COALESCE(q.term_owner,q.generation_id) AND n.key_id=q.key_id
WHERE q.pack_id=? AND q.generation_id=?
ORDER BY n.locale,n.kind,n.registry,n.name_order,n.base_order,q.resource_id`, pack, generation)
}

// RejectAlphaReceipt injects a failure after the scoped evidence write.
// This trigger exists only in the caller's disposable test database.
func RejectAlphaReceipt(t testing.TB, db *sql.DB) func() {
	t.Helper()
	exec(t, db, `CREATE TRIGGER refuse_alpha_success BEFORE INSERT ON mod_content_runs
	WHEN NEW.status='succeeded' AND EXISTS(SELECT 1 FROM pack_mods WHERE pack_id=NEW.pack_id AND id=NEW.mod_id AND file_name='alpha.jar')
	BEGIN SELECT RAISE(ABORT,'refused test receipt'); END`)
	return func() { exec(t, db, "DROP TRIGGER refuse_alpha_success") }
}

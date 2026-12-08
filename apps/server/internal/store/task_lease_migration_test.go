package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestTaskLeaseSequenceUpgradePreservesHistoryAndStateConstraints(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lease-upgrade.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err = configure(db); err != nil {
		t.Fatal(err)
	}
	if err = ensureMigrationTable(db); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	var before, next []migration
	for _, migration := range migrations {
		if migration.version <= 48 {
			before = append(before, migration)
		} else {
			next = append(next, migration)
		}
	}
	if err = applyMigrationBatch(db, before); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`INSERT INTO tasks(id,kind,title,status,created_at,updated_at) VALUES('queued','index','Queued','queued',1,1)`,
		`INSERT INTO tasks(id,kind,title,status,lease_owner,lease_epoch,lease_expires_at,created_at,updated_at) VALUES('active','index','Active','running','worker',7,1000,1,1)`,
		`INSERT INTO task_events(id,task_id,sequence,status,created_at) VALUES('e1','queued',1,'leased',1),('e2','queued',2,'leased',2)`,
	} {
		if _, err = db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err = applyMigrationBatch(db, next); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{"queued": 2, "active": 7} {
		var count int
		if err = db.QueryRow(`SELECT lease_sequence FROM tasks WHERE id=?`, id).Scan(&count); err != nil || count != want {
			t.Fatal("migration lost execution high-water mark", id, count, err)
		}
	}
	if _, err = db.Exec(`UPDATE tasks SET status='leased',lease_owner='same-worker',lease_epoch=lease_sequence+1,lease_sequence=lease_sequence+1,lease_expires_at=1000 WHERE id='queued'`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE tasks SET status='queued',lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL WHERE id='queued'`); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`UPDATE tasks SET lease_sequence=0 WHERE id='queued'`,
		`UPDATE tasks SET lease_sequence=4 WHERE id='queued'`,
		`UPDATE tasks SET status='leased',lease_owner='worker',lease_epoch=4,lease_sequence=5,lease_expires_at=1000 WHERE id='queued'`,
		`UPDATE tasks SET lease_epoch=3 WHERE id='queued'`,
	} {
		if _, err = db.Exec(query); err == nil {
			t.Fatal("execution counter or original lease state constraint bypassed", query)
		}
	}
	if err = CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
	if err = migrate(db); err != nil {
		t.Fatal("repeat startup", err)
	}
	var counter, events int
	if err = db.QueryRow(`SELECT lease_sequence,(SELECT count(*) FROM task_events) FROM tasks WHERE id='queued'`).Scan(&counter, &events); err != nil || counter != 3 || events != 2 {
		t.Fatal("repeated upgrade changed durable history", counter, events, err)
	}
}

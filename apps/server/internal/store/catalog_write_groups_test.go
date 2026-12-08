package store

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"mpackstation/internal/catalogtext"
)

func TestCatalogGroupedWritesKeepOrderConstraintsAndRollback(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	if _, err := f.db.Exec(`CREATE TABLE grouping_probe(id INTEGER PRIMARY KEY, parent INTEGER REFERENCES grouping_probe(id)); CREATE TABLE grouping_order(id INTEGER PRIMARY KEY AUTOINCREMENT,value INTEGER); CREATE TRIGGER grouping_audit AFTER INSERT ON grouping_probe BEGIN INSERT INTO grouping_order(value) VALUES(NEW.id); END`); err != nil {
		t.Fatal(err)
	}
	writer := catalogBatchWriter{repo: f.repo, ctx: context.Background()}
	for i := 1; i <= 130; i++ {
		var parent any
		if i > 1 {
			parent = i - 1
		}
		if err := writer.exec(`INSERT INTO grouping_probe(id,parent) VALUES(?,?)`, i, parent); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.flush(); err != nil {
		t.Fatal(err)
	}
	if writer.metrics.Operations != 130 || writer.metrics.Statements != 3 {
		t.Fatal(writer.metrics)
	}
	rows, err := f.db.Query(`SELECT value FROM grouping_order ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; rows.Next(); i++ {
		var value int
		if err = rows.Scan(&value); err != nil || value != i {
			t.Fatal(value, i, err)
		}
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	// An invalid row inside one grouped statement rolls back the entire batch.
	for _, id := range []int{131, 130, 132} {
		if err = writer.exec(`INSERT INTO grouping_probe(id,parent) VALUES(?,?)`, id, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err = writer.flush(); err == nil {
		t.Fatal("duplicate row accepted")
	}
	var count int
	if err = f.db.QueryRow(`SELECT count(*) FROM grouping_probe`).Scan(&count); err != nil || count != 130 {
		t.Fatal(count, err)
	}
}

func TestCatalogWriteGroupingDoesNotCrossDependencyOrCallback(t *testing.T) {
	insert := func(i int) catalogWriteOperation {
		return catalogWriteOperation{query: `INSERT INTO probe(id) VALUES(?)`, args: []any{i}}
	}
	callback := catalogWriteOperation{apply: func(*Repository) error { return nil }}
	for _, tail := range []catalogWriteOperation{callback, {query: `UPDATE probe SET id=?`, args: []any{2}}, {query: `INSERT INTO other(id) VALUES(?)`, args: []any{2}}} {
		_, count := catalogWriteGroup([]catalogWriteOperation{insert(1), tail, insert(3)})
		if count != 1 {
			t.Fatal("reordered dependent writes")
		}
	}
}

func TestCatalogPinyinSyllableGroupsPreserveEveryOrdinal(t *testing.T) {
	for _, name := range []string{"通用机械的高级竹门", strings.Repeat("竹", 130)} {
		f := newProjectJournalFixture(t, true)
		c := Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: name}}}}}
		gen := publishQueryFixture(t, f, c, "grouped-syllables")
		form, err := catalogtext.Pinyin(name)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := f.db.Query(`SELECT s.syllable_no,s.syllable,s.first_letter FROM catalog_query_pinyin_syllables s JOIN catalog_query_terms t ON t.id=s.term_id WHERE s.pack_id='journal-pack' AND s.generation_id=? AND t.locale='zh_cn' ORDER BY s.syllable_no`, gen)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for rows.Next() {
			var i int
			var value, initial string
			if err = rows.Scan(&i, &value, &initial); err != nil {
				t.Fatal(err)
			}
			if i != len(got) || initial != string([]rune(value)[0]) {
				t.Fatal(i, value, initial)
			}
			got = append(got, value)
		}
		if err = rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
		if !reflect.DeepEqual(got, form.Syllables) {
			t.Fatal(fmt.Sprintf("got %d expected %d", len(got), len(form.Syllables)))
		}
		if err = CheckIntegrity(f.db); err != nil {
			t.Fatal(err)
		}
	}
}

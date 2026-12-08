package service

import (
	"context"
	"testing"
)

func TestLocateAdvancementSourcesUsesExactKeyAndPackScope(t *testing.T) {
	ctx := context.Background()
	db, api, packID, _ := newP7Fixture(t)
	defer db.Close()
	seedPack(t, db, packID, false)
	other, err := api.CreatePack(ctx, CreatePackInput{Name: "Other advancements", MCVersion: "1.20.1", Loader: "fabric", LoaderVersion: "0.15"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	add := func(id, pack, member, key string) {
		t.Helper()
		mustExec(t, db, `INSERT INTO mod_content(id,pack_id,mod_id,modid,version,kind,path,key,payload,is_dynamic,parse_error,parsed_at)
			VALUES(?,?,?,'demo','1','advancement',?,?, '{"display":{"title":"Parent"}}',0,'',1)`, id, pack, member, "data/demo/advancement/"+id+".json", key)
	}
	var vanilla, otherVanilla string
	for _, entry := range []struct {
		pack   string
		member *string
	}{{packID, &vanilla}, {other.ID, &otherVanilla}} {
		if err := db.QueryRow(`SELECT id FROM pack_mods WHERE pack_id=? AND origin='builtin'`, entry.pack).Scan(entry.member); err != nil {
			t.Fatal(err)
		}
	}
	add("parent-jei", packID, "pm-jei", "demo:root")
	add("similar-jei", packID, "pm-jei", "demo:root-2")
	add("parent-same-source", packID, vanilla, "demo:root")
	add("parent-other-pack", other.ID, otherVanilla, "demo:root")
	resolved, err := api.LocateAdvancementSources(ctx, packID, "demo:root", vanilla)
	if err != nil || len(resolved.Sources) != 1 || resolved.Sources[0].SourceID != "pm-jei" || resolved.Sources[0].Item.ID != "parent-jei" {
		t.Fatalf("lookup = %+v, %v", resolved, err)
	}
	mustExec(t, db, `UPDATE pack_mods SET status='disabled' WHERE id='pm-jei'`)
	resolved, err = api.LocateAdvancementSources(ctx, packID, "demo:root", vanilla)
	if err != nil || len(resolved.Sources) != 0 {
		t.Fatalf("disabled lookup = %+v, %v", resolved, err)
	}
}

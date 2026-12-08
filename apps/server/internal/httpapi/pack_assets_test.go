package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"mpackstation/internal/service"
)

func TestPackAssetHTTPReclassificationAndPackBoundary(t *testing.T) {
	handler, db := p3Router(t)
	defer db.Close()
	a := service.New(db)
	ctx := context.Background()
	pack, err := a.CreatePack(ctx, service.CreatePackInput{Name: "Assets", MCVersion: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.247"}, "assets")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, err := z.Create("pack.mcmeta")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte(`{"pack":{"pack_format":34,"description":"HTTP resourcepack"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "resourcepacks"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resourcepacks", "gui.zip"), b.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE packs SET instance_dir=? WHERE id=?", dir, pack.ID); err != nil {
		t.Fatal(err)
	}
	hash := sha1.Sum(b.Bytes())
	mod, err := a.AddLocalPackMod(ctx, pack.ID, service.LocalModInput{DisplayName: "GUI", FileName: "gui.zip", SHA1: hex.EncodeToString(hash[:]), Size: int64(b.Len()), Required: true}, "local")
	if err != nil {
		t.Fatal(err)
	}
	res := p3Do(t, handler, http.MethodPost, "/api/packs/wrong-pack/mods/"+mod.ID+"/reclassify-resourcepack", bytes.NewBufferString("{}"))
	if res.Code != 404 {
		t.Fatalf("cross pack=%d %s", res.Code, res.Body.String())
	}
	res = p3Do(t, handler, http.MethodPost, "/api/packs/"+pack.ID+"/mods/"+mod.ID+"/reclassify-resourcepack", bytes.NewBufferString("{}"))
	if res.Code != 200 {
		t.Fatalf("reclassification=%d %s", res.Code, res.Body.String())
	}
	var asset service.PackAsset
	if err := json.Unmarshal(res.Body.Bytes(), &asset); err != nil {
		t.Fatal(err)
	}
	if asset.Kind != "resourcepack" || asset.LogicalPath != "resourcepacks/gui.zip" {
		t.Fatalf("response=%+v", asset)
	}
	res = p3Do(t, handler, http.MethodGet, "/api/packs/"+pack.ID+"/assets", nil)
	if res.Code != 200 {
		t.Fatalf("list=%d %s", res.Code, res.Body.String())
	}
	var page struct {
		Items []service.PackAsset `json:"items"`
		Total int                 `json:"total"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Total != 1 {
		t.Fatalf("page=%+v", page)
	}
	res = p3Do(t, handler, http.MethodGet, "/api/packs/wrong-pack/assets", nil)
	if res.Code != 404 {
		t.Fatalf("missing pack=%d", res.Code)
	}
}

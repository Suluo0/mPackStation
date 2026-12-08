package service

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mpackstation/internal/provider"
)

// A1 验收（一）：导入登记一个模组时，来源身份与获取方式必须一起落库。
//
// 这三样以前一样都不写 —— 导入把每个模组记成 source=local + project_id=NULL，
// 于是「重新拿到这个 jar」这件事在下游无从下手：批量解析报 local mod has no
// persisted jar bytes、构建报 188 个模组没有可下载地址、物品目录把模组全判为
// 未解析。这个用例钉住的是「清单里本来就有的身份，别再丢掉」。
func TestAddImportedPackModKeepsSourceIdentityAndLocation(t *testing.T) {
	db, app, packID, _ := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()

	const (
		sha1Hex   = "853deece496debf2c04941db954fc881ee786d10"
		sha256Hex = "bac3dc6ff6238cb74716cf6109c21dee480f0156d81a62911cd16c9fe91204aa"
		cdnURL    = "https://cdn.modrinth.com/data/u6dRKJwZ/versions/v-1/jei.jar"
	)
	if _, err := app.AddImportedPackMod(ctx, packID, ImportedModInput{
		DisplayName: "Just Enough Items", FileName: "jei.jar",
		SHA1: sha1Hex, SHA256: sha256Hex, Size: 2293143, Required: true,
		PlanSource: "modrinth", PlanProjectID: "u6dRKJwZ", PlanVersionID: "v-1",
		DownloadURL: cdnURL, LocalPath: "mods/jei.jar",
	}, "test"); err != nil {
		t.Fatalf("AddImportedPackMod: %v", err)
	}

	var source, projectID, versionID string
	if err := db.QueryRow(
		`SELECT source, COALESCE(project_id,''), COALESCE(version_id,'') FROM pack_mods WHERE pack_id=?`, packID,
	).Scan(&source, &projectID, &versionID); err != nil {
		t.Fatal(err)
	}
	if source != "modrinth" || projectID != "u6dRKJwZ" || versionID != "v-1" {
		t.Fatalf("平台身份没有落库: source=%q project=%q version=%q", source, projectID, versionID)
	}

	locations, err := app.repo.ModFileLocations(ctx, sha1Hex)
	if err != nil {
		t.Fatalf("ModFileLocations: %v", err)
	}
	// 直链 + 实例内路径，两条都要登记 —— 前者能联网取回，后者能本地读。
	if len(locations) != 2 {
		t.Fatalf("期望登记 2 条位置（直链 + 实例内路径），实得 %d 条: %v", len(locations), locations)
	}
}

// A1 验收（二）：没有平台身份的模组（清单只给了一条 CDN 直链）也必须能解析。
//
// 这是修复前最典型的失败：source=local 的模组被 fetchModJarBytes 直接放弃，
// 连试都不试。现在它应该顺着 file_locations 里登记的地址把字节取回来。
func TestFetchModJarBytesFallsBackToRecordedLocation(t *testing.T) {
	body := []byte("a mod jar fetched from a bare cdn url")
	sum1 := sha1.Sum(body)
	sum256 := sha256.Sum256(body)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	db, app, packID, _ := newP7Fixture(t)
	defer db.Close()
	app.SetDirectDownloader(provider.NewDirectDownloadExecutor(provider.URLPolicy{AllowPrivateNetworks: true}, srv.Client()))
	ctx := context.Background()

	if _, err := app.AddImportedPackMod(ctx, packID, ImportedModInput{
		DisplayName: "Direct Mod", FileName: "direct.jar",
		SHA1: hex.EncodeToString(sum1[:]), SHA256: hex.EncodeToString(sum256[:]),
		Size: int64(len(body)), Required: true,
		DownloadURL: srv.URL + "/direct.jar",
	}, "test"); err != nil {
		t.Fatalf("AddImportedPackMod: %v", err)
	}

	mods, err := app.repo.ListPackMods(ctx, packID)
	if err != nil {
		t.Fatalf("ListPackMods: %v", err)
	}
	if len(mods) != 1 {
		t.Fatalf("期望 1 个模组，实得 %d 个", len(mods))
	}
	if mods[0].Source != "local" {
		t.Fatalf("直链模组应记 local（无平台身份），实得 %q", mods[0].Source)
	}

	got, err := app.fetchModJarBytes(ctx, mods[0])
	if err != nil {
		t.Fatalf("登记过地址的模组应能取回字节，实得 %v", err)
	}
	if string(got) != string(body) {
		t.Fatalf("取回的字节不一致: %q", got)
	}
	if hits == 0 {
		t.Fatal("一次请求都没发出，说明没有走登记的位置")
	}
}

// A1 验收（三）：实在拿不到字节时，错误里要能看出「哪几条路试过、各自为什么失败」。
// 这正是 B1 之前的痛点：只有一句 failed to fetch content，排查要反查数据库。
func TestFetchModJarBytesReportsEveryAttemptedRoute(t *testing.T) {
	db, app, packID, _ := newP7Fixture(t)
	defer db.Close()
	ctx := context.Background()

	if _, err := app.AddImportedPackMod(ctx, packID, ImportedModInput{
		DisplayName: "Orphan Mod", FileName: "orphan.jar",
		SHA1:   "00112233445566778899aabbccddeeff00112233",
		SHA256: "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff",
		Size:   1024, Required: true,
		LocalPath: "mods/orphan.jar", // 只有实例内路径：本轮解析不了根目录
	}, "test"); err != nil {
		t.Fatalf("AddImportedPackMod: %v", err)
	}

	mods, err := app.repo.ListPackMods(ctx, packID)
	if err != nil || len(mods) != 1 {
		t.Fatalf("ListPackMods: %v (%d 个)", err, len(mods))
	}
	_, err = app.fetchModJarBytes(ctx, mods[0])
	if err == nil {
		t.Fatal("没有任何可用来源时应当失败")
	}
	msg := err.Error()
	for _, want := range []string{"local", "mods/orphan.jar"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("错误信息应提到 %q，实得: %s", want, msg)
		}
	}
}

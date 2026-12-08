package provider

import (
	"encoding/json"
	"testing"
)

/* 这两条用例锁住的是 A3 的真实根因：CurseForge 与 Modrinth 对同一语义字段的
JSON 形状不一致（数字 vs 字符串、对象 vs 字符串）。写死成单侧形状时，
解码会在 Unmarshal 阶段整条炸掉，表现是「搜索能出结果、点进去才 500」——
因为点进去那条路会额外回查项目详情或版本列表。

真正的线上响应会随平台演进而变，所以这里锁的是「两种形状都能收」这个性质，
不是某一家的具体字段。*/

func TestFlexStringAcceptsNumberAndString(t *testing.T) {
	var v struct {
		Relation flexString `json:"relationType"`
	}
	if err := json.Unmarshal([]byte(`{"relationType":3}`), &v); err != nil {
		t.Fatalf("数字形态解码失败: %v", err)
	}
	if v.Relation.String() != "3" {
		t.Fatalf("数字形态应归一成 \"3\"，实得 %q", v.Relation.String())
	}
	if err := json.Unmarshal([]byte(`{"relationType":"required"}`), &v); err != nil {
		t.Fatalf("字符串形态解码失败: %v", err)
	}
	if v.Relation.String() != "required" {
		t.Fatalf("字符串形态应保持原样，实得 %q", v.Relation.String())
	}
	if err := json.Unmarshal([]byte(`{"relationType":null}`), &v); err != nil {
		t.Fatalf("null 解码失败: %v", err)
	}
	if v.Relation.String() != "" {
		t.Fatalf("null 应归一成空串，实得 %q", v.Relation.String())
	}
	if err := json.Unmarshal([]byte(`{"relationType":{"a":1}}`), &v); err != nil {
		t.Fatalf("未知形态不该让整条响应失败: %v", err)
	}
}

func TestFlexStringSliceAcceptsObjectsAndStrings(t *testing.T) {
	var v struct {
		Categories flexStringSlice `json:"categories"`
	}
	// CurseForge：对象数组，取 slug；slug 缺失时退 name。
	if err := json.Unmarshal([]byte(`{"categories":[
		{"id":4,"name":"Fabric","slug":"fabric","url":"x"},
		{"id":6,"name":"NeoForge","slug":""}
	]}`), &v); err != nil {
		t.Fatalf("对象数组解码失败: %v", err)
	}
	if len(v.Categories) != 2 || v.Categories[0] != "fabric" || v.Categories[1] != "NeoForge" {
		t.Fatalf("对象数组归一结果不符: %#v", v.Categories)
	}
	// Modrinth：字符串数组。
	if err := json.Unmarshal([]byte(`{"categories":["forge","neoforge"]}`), &v); err != nil {
		t.Fatalf("字符串数组解码失败: %v", err)
	}
	if len(v.Categories) != 2 || v.Categories[1] != "neoforge" {
		t.Fatalf("字符串数组归一结果不符: %#v", v.Categories)
	}
	// 空数组与 null 都不该炸。
	for _, raw := range []string{`{"categories":[]}`, `{"categories":null}`} {
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatalf("%s 解码失败: %v", raw, err)
		}
	}
}

/* 这一条锁的是「CF 版本响应能整体解码」——A3 的第一次 500 就出在这里。
CF 的 dependencies[].relationType 是数字，写死成 string 时整条 versions
列表解码失败，于是「点开版本列表」直接 500。*/
/* 这一条锁的是 A3 的第二个根因：CurseForge 的 hashAlgo 里 2 是 MD5，不是 SHA-256。
把它塞进 SHA256 字段后，每个 CF 模组都带着一个 32 位的假 SHA-256，下载回来按
SHA-256 复核必然不等 —— 添加一律以 invalid_sha1 失败，也就是「CF 模组全都装不上」。*/
func TestFileHashAlgoTwoIsMD5NotSHA256(t *testing.T) {
	var f File
	raw := []byte(`{"id":9068145,"fileName":"a.jar","downloadUrl":"https://x/a.jar",
		"fileLength":12,"hashes":[{"value":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","algo":1},
		{"value":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","algo":2}]}`)
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("CF file 解码失败: %v", err)
	}
	if f.SHA1 != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("algo 1 应落 SHA1，实得 %q", f.SHA1)
	}
	if f.MD5 != "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" {
		t.Fatalf("algo 2 应落 MD5，实得 %q", f.MD5)
	}
	if f.SHA256 != "" {
		t.Fatalf("algo 2 绝不能落进 SHA256，实得 %q", f.SHA256)
	}
	// Modrinth 的 hashes 是对象形态，sha512 要照常拿到（mrpack 清单要用）。
	var m File
	if err := json.Unmarshal([]byte(`{"filename":"b.jar","url":"https://y/b.jar","primary":true,
		"hashes":{"sha1":"c1","sha512":"c512"}}`), &m); err != nil {
		t.Fatalf("Modrinth file 解码失败: %v", err)
	}
	if m.SHA1 != "c1" || m.SHA512 != "c512" || m.Name != "b.jar" || m.DownloadURL != "https://y/b.jar" {
		t.Fatalf("Modrinth file 归一结果不符: %#v", m)
	}
}

func TestVersionWireDecodesCurseForgeShape(t *testing.T) {
	raw := []byte(`[{
		"id": 9068145,
		"name": "1.0.0",
		"displayName": "1.0.0",
		"fileName": "a.jar",
		"downloadUrl": "https://edge.forgecdn.net/files/9068/145/a.jar",
		"fileLength": 1234,
		"gameVersions": ["1.21.1", "NeoForge", "Client"],
		"hashes": [{"value": "abc", "algo": 1}],
		"dependencies": [{"modId": 1, "relationType": 3}],
		"fileDate": "2026-10-05T09:39:52Z"
	}]`)
	var out []versionWire
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("CF 版本响应解码失败（A3 回归）: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("应解码出 1 条，实得 %d", len(out))
	}
	v, err := out[0].toVersion("238222")
	if err != nil {
		t.Fatalf("toVersion 失败: %v", err)
	}
	if v.ID != "9068145" {
		t.Fatalf("版本 ID 反解不符: %q", v.ID)
	}
	if v.Dependencies[0].Kind != "3" {
		t.Fatalf("relationType 应归一成 \"3\"，实得 %q", v.Dependencies[0].Kind)
	}
	if len(v.Loaders) != 1 || v.Loaders[0] != "NeoForge" {
		t.Fatalf("加载器应从混装 gameVersions 里分出来，实得 %#v", v.Loaders)
	}
	if len(v.GameVersions) != 1 || v.GameVersions[0] != "1.21.1" {
		t.Fatalf("游戏版本应剔除加载器与 side 标记，实得 %#v", v.GameVersions)
	}
}

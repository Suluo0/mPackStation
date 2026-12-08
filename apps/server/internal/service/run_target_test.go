package service

// 运行目标解析的验收（用户 2026-10-06 口径）：
// 选了项目就应该有目录，不该让玩家手填路径。三条断言：
//  1. 该包最近安装的目录仍在磁盘上 → 直接用，source=install；
//  2. 安装记录指向已不存在的目录（包改名/目录被删）→ 跳过死记录，
//     兜底 <dataDir>/instances/<包名清洗>，source=default；
//  3. 该包最新的 ready mrpack 产物要一起带出来，供「安装游戏文件」零参数起步。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPackRunTargetDeadInstallFallsBackToDefault(t *testing.T) {
	db, app, packID, versionID := newP7Fixture(t)
	defer db.Close()
	seedPack(t, db, packID, false)
	dead := filepath.Join(t.TempDir(), "gone-instance")
	// 故意不创建目录 —— 记录指向一个不存在的路径。
	mustExec(t, db, `INSERT INTO launcher_installs(id,minecraft_dir,version_id,loader,mc_version,pack_id,task_id,installed_at)
		VALUES('li-dead',?, 'neoforge-21.1.247','neoforge','1.21.1',?,'',?)`,
		dead, packID, time.Now().UnixMilli())
	// 一个 ready 的 mrpack 产物，供「安装游戏文件」零参数起步。
	mustExec(t, db, `INSERT INTO artifacts(id,pack_id,pack_version_id,path,file_name,sha256,size_bytes,source_fingerprint,status,kind,created_at)
		VALUES('art-rt',?,?, 'p.zip','p.zip','a09a038dc7c205ba1f03916250730bbaa27213117637ef31f52821d2f0bea80b',1,'','ready','mrpack',?)`,
		packID, versionID, time.Now().UnixMilli())

	target, err := app.PackRunTarget(context.Background(), packID)
	if err != nil {
		t.Fatalf("PackRunTarget: %v", err)
	}
	if target.Source != "default" {
		t.Fatalf("死安装记录应被跳过，source=%s", target.Source)
	}
	if !strings.Contains(target.MinecraftDir, "instances") {
		t.Fatalf("默认目录应在 <dataDir>/instances 下，got %q", target.MinecraftDir)
	}
	if target.Install != nil {
		t.Fatalf("死记录不应作为 install 返回，got %+v", target.Install)
	}
	if target.ArtifactID == "" {
		t.Fatalf("该包有 ready mrpack 产物时应带回 artifactId")
	}
}

func TestPackRunTargetAliveInstallWins(t *testing.T) {
	db, app, packID, _ := newP7Fixture(t)
	defer db.Close()
	seedPack(t, db, packID, false)
	alive := filepath.Join(t.TempDir(), "real-instance")
	if err := os.MkdirAll(alive, 0o755); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO launcher_installs(id,minecraft_dir,version_id,loader,mc_version,pack_id,task_id,installed_at)
		VALUES('li-alive',?, 'neoforge-21.1.247','neoforge','1.21.1',?,'',?)`,
		alive, packID, time.Now().UnixMilli())

	target, err := app.PackRunTarget(context.Background(), packID)
	if err != nil {
		t.Fatalf("PackRunTarget: %v", err)
	}
	if target.Source != "install" || target.Install == nil {
		t.Fatalf("存活安装记录应被采用，source=%s install=%+v", target.Source, target.Install)
	}
	if !strings.EqualFold(filepath.Clean(target.MinecraftDir), filepath.Clean(alive)) {
		t.Fatalf("目录应取安装记录 %q，got %q", alive, target.MinecraftDir)
	}
	if target.Install.VersionID != "neoforge-21.1.247" {
		t.Fatalf("versionId 应来自安装记录，got %q", target.Install.VersionID)
	}
	bound, err := app.BindPackInstanceDir(context.Background(), packID, alive)
	if err != nil || bound.Source != "bound" || bound.Install == nil || bound.Install.VersionID != "neoforge-21.1.247" {
		t.Fatalf("bound instance lost its install record: %+v, %v", bound, err)
	}
}

package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/platform"
)

func vcsFixture(t *testing.T) (*API, string, string) {
	t.Helper()
	if !platform.GitAvailable() {
		t.Fatal("VCS tests require Git on PATH")
	}
	a, _, packID := p6Fixture(t)
	dir := t.TempDir()
	if err := a.repo.SetPackInstanceDir(context.Background(), packID, dir); err != nil {
		t.Fatal(err)
	}
	return a, packID, dir
}

func vcsWrite(t *testing.T, dir, path, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, path), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
func vcsGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runGit(dir, args...)
	if err != nil {
		t.Fatalf("git %v: %s %v", args, out, err)
	}
	return out
}

func TestVCSMaterializesPayloadQuestAndStableStatus(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	ctx := context.Background()
	doc, rev, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "test", Title: "中文配方", Payload: []byte(`{"schema_version":1,"type":"shapeless","input":[{"item":"minecraft:iron_ingot"}],"output":{"item":"minecraft:iron_nugget","count":9}}`)}, "vcs-content")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.SaveQuestDraft(ctx, packID, questBase(), 0, "vcs-quest"); err != nil {
		t.Fatal(err)
	}
	vcsWrite(t, dir, "private.txt", "not automatically selected")
	st, err := a.VCSInit(ctx, packID)
	if err != nil || st.Error != "" {
		t.Fatalf("init: %#v %v", st, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "content", doc.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var file VCSContentFile
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if string(file.Revision.Payload) == "" || file.Revision.ID != rev.ID || file.Document.Title != "中文配方" {
		t.Fatalf("snapshot missing editable revision: %s", data)
	}
	questData, err := os.ReadFile(filepath.Join(dir, "quests", "book.json"))
	if err != nil {
		t.Fatal(err)
	}
	var quest VCSQuestFile
	if err := json.Unmarshal(questData, &quest); err != nil || len(quest.Book.Revision.Draft.Nodes) != 2 || len(quest.Book.Revision.Draft.Edges) != 1 {
		t.Fatalf("quest snapshot: %s %v", questData, err)
	}
	if !strings.Contains(vcsGit(t, dir, "show", "HEAD:content/"+doc.ID+".json"), "iron_nugget") {
		t.Fatal("Git lacks payload")
	}
	if strings.Contains(vcsGit(t, dir, "ls-tree", "-r", "--name-only", "HEAD"), "private.txt") {
		t.Fatal("init committed unrelated file")
	}
	stamp := time.Unix(1700000000, 0)
	if err := os.Chtimes(filepath.Join(dir, packLogFile), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	st, err = a.VCSStatus(ctx, packID)
	if err != nil || len(st.Changes) != 1 || st.Changes[0].Path != "private.txt" {
		t.Fatalf("status should stay clean except private file: %#v %v", st, err)
	}
	info, err := os.Stat(filepath.Join(dir, packLogFile))
	if err != nil || !info.ModTime().Equal(stamp) {
		t.Fatal("refresh rewrites unchanged manifest")
	}
	logs, err := a.VCSHistory(ctx, packID, 30)
	if err != nil || len(logs) != 1 || logs[0].ChangedFiles != 4 || logs[0].Message != "初始提交：包清单与自建内容" {
		t.Fatalf("history: %#v %v", logs, err)
	}
}

func TestVCSSelectedCommitExcludesStagedFilesAndLiteralPaths(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	ctx := context.Background()
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"中文 配方.json", "already-staged.txt", "-dash.txt", "[literal].txt"} {
		vcsWrite(t, dir, path, "one")
	}
	vcsGit(t, dir, "add", "--", "already-staged.txt")
	if _, err := a.VCSCommitAll(ctx, packID, "只提交中文文件", []string{"中文 配方.json"}); err != nil {
		t.Fatal(err)
	}
	names := vcsGit(t, dir, "diff-tree", "--no-commit-id", "--name-only", "-r", "-z", "HEAD")
	if names != "中文 配方.json\x00" {
		t.Fatalf("commit leaked unrelated staging: %q", names)
	}
	if got := vcsGit(t, dir, "diff", "--cached", "--name-only"); strings.TrimSpace(got) != "already-staged.txt" {
		t.Fatalf("unrelated index lost: %q", got)
	}
	if _, err := a.VCSCommitAll(ctx, packID, "literal paths", []string{"-dash.txt", "[literal].txt"}); err != nil {
		t.Fatal(err)
	}
	names = vcsGit(t, dir, "diff-tree", "--no-commit-id", "--name-only", "-r", "-z", "HEAD")
	if !strings.Contains(names, "-dash.txt\x00") || !strings.Contains(names, "[literal].txt\x00") || strings.Contains(names, "already-staged") {
		t.Fatalf("literal commit: %q", names)
	}
	if _, err := a.VCSCommitAll(ctx, packID, "empty must reject", nil); err == nil {
		t.Fatal("empty selection commits all")
	}
	for _, path := range []string{"../outside", ".", ":(glob)*", "not-changed"} {
		if _, err := a.VCSCommitAll(ctx, packID, "reject path", []string{path}); err == nil {
			t.Fatalf("invalid/stale selection accepted: %q", path)
		}
	}
}

func TestVCSDefaultIgnoreKeepsLauncherFilesOutOfRecipeChanges(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	ctx := context.Background()
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	const recipe = "kubejs/data/minecraft/recipe/iron_block.json"
	for _, name := range []string{
		".mpack-install/complete.json", ".mpack-install/stage/source",
		".mpack-launcher.lock", "cache/neoforge-21.1.247-installer.jar",
		"neoforge-21.1.247-installer.jar.log", "forge-1.20.1-installer.jar.log",
		recipe,
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0700); err != nil {
			t.Fatal(err)
		}
		vcsWrite(t, dir, name, "{}")
	}
	status, err := a.VCSStatus(ctx, packID)
	if err != nil || len(status.Changes) != 1 || status.Changes[0].Path != recipe {
		t.Fatalf("expected only project recipe: %+v %v", status.Changes, err)
	}
}

func TestVCSRenameDeleteAndGitignorePreserved(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	ctx := context.Background()
	ignore := "# my rules\nsecret/\n"
	vcsWrite(t, dir, ".gitignore", ignore)
	if _, err := a.VCSInit(ctx, packID); err != nil {
		t.Fatal(err)
	}
	vcsWrite(t, dir, "旧名.txt", "same")
	if _, err := a.VCSCommitAll(ctx, packID, "add", []string{"旧名.txt"}); err != nil {
		t.Fatal(err)
	}
	vcsGit(t, dir, "mv", "--", "旧名.txt", "新名.txt")
	st, err := a.VCSStatus(ctx, packID)
	if err != nil || len(st.Changes) != 1 || st.Changes[0].Path != "新名.txt" || st.Changes[0].OldPath != "旧名.txt" || st.Changes[0].Status != "R " {
		t.Fatalf("rename status: %#v %v", st, err)
	}
	if _, err := a.VCSCommitAll(ctx, packID, "rename", []string{"新名.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "新名.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VCSCommitAll(ctx, packID, "delete", []string{"新名.txt"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil || string(data) != ignore {
		t.Fatal("custom gitignore overwritten")
	}
}

func TestVCSRefusesBoundMissingDirectoryAndParentRepository(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	ctx := context.Background()
	missing := filepath.Join(dir, "missing")
	if err := a.repo.SetPackInstanceDir(ctx, packID, missing); err != nil {
		t.Fatal(err)
	}
	if _, err := a.MaterializePack(ctx, packID); err == nil {
		t.Fatal("missing explicit binding silently recreated")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("created missing binding")
	}
	vcsGit(t, dir, "init")
	child := filepath.Join(dir, "child")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.SetPackInstanceDir(ctx, packID, child); err != nil {
		t.Fatal(err)
	}
	vcsWrite(t, child, "candidate.txt", "no")
	if _, err := a.VCSCommitAll(ctx, packID, "parent must reject", []string{"candidate.txt"}); err == nil {
		t.Fatal("committed to parent repository")
	}
}

func TestParseVCSStatusPreservesWhitespaceAndRejectsIncompleteRecords(t *testing.T) {
	changes, err := parseVCSStatus(" M leading space \x00R  new -> name\x00old\x00")
	if err != nil || len(changes) != 2 || changes[0].Path != "leading space " || changes[0].Status != " M" || changes[1].Path != "new -> name" || changes[1].OldPath != "old" {
		t.Fatalf("status=%#v %v", changes, err)
	}
	for _, raw := range []string{"x\x00", "R  target\x00"} {
		if _, err := parseVCSStatus(raw); err == nil {
			t.Fatalf("invalid accepted: %q", raw)
		}
	}
}

func TestVCSMaterializationErrorsAreNotHidden(t *testing.T) {
	a, packID, dir := vcsFixture(t)
	ctx := context.Background()
	if _, _, err := a.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "blocked", Title: "blocked", Payload: []byte(`{"schema_version":1,"type":"shapeless","input":[{"item":"minecraft:stone"}],"output":{"item":"minecraft:stone","count":1}}`)}, "write-error"); err != nil {
		t.Fatal(err)
	}
	vcsWrite(t, dir, "content", "a file cannot be a content folder")
	if _, err := a.MaterializePack(ctx, packID); err == nil {
		t.Fatal("content write failure reported as success")
	}
	if _, err := a.VCSStatus(ctx, packID); err == nil {
		t.Fatal("status hid failed export")
	}
}

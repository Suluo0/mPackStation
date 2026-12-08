package service

// Formal regressions for B-14 input identity. A commit authority is only as
// good as the input it binds: if the version is derived from the *shape* of the
// input (field lengths, counts, path strings) then two different inputs share
// one authority and the "the input was replaced" check never fires.

import (
	"encoding/json"
	"testing"
)

func TestBuildInputVersionBindsSnapshotBytes(t *testing.T) {
	a := BuildTaskPayload{PackID: "pack-1", PackVersionID: "version-1", ExportDirName: "export",
		LockSnapshot: json.RawMessage(`{"v":1}`)}
	b := a
	b.LockSnapshot = json.RawMessage(`{"v":2}`)
	if buildInputVersion(&a) == buildInputVersion(&b) {
		t.Fatal("different snapshot bytes of equal length share the same build input version")
	}
}

func TestBuildInputVersionBindsPackVersion(t *testing.T) {
	a := BuildTaskPayload{PackID: "pack-1", PackVersionID: "version-1", ExportDirName: "export"}
	b := a
	b.PackVersionID = "version-2"
	if buildInputVersion(&a) == buildInputVersion(&b) {
		t.Fatal("different pack version IDs share the same build input version")
	}
}

func TestBuildInputVersionBindsFileBytes(t *testing.T) {
	a := BuildTaskPayload{PackID: "pack-1", PackVersionID: "version-1", ExportDirName: "export",
		Files: []BuildTaskFile{{Path: "manifest.json", Content: "e30="}}}
	b := a
	b.Files = []BuildTaskFile{{Path: "manifest.json", Content: "W10="}}
	if buildInputVersion(&a) == buildInputVersion(&b) {
		t.Fatal("different build file bytes of equal length share the same build input version")
	}
}

func TestPublishInputVersionBindsRemoteVersion(t *testing.T) {
	a := PublishTaskPayload{PackID: "pack-1", PackVersionID: "version-1", Provider: "modrinth",
		ArtifactID: "artifact-1", ProjectID: "project-1", VersionID: "remote-1"}
	b := a
	b.VersionID = "remote-2"
	if publishInputVersion(&a) == publishInputVersion(&b) {
		t.Fatal("different remote version IDs share the same publish input version")
	}
}

// Field concatenation must not let two different field splits collide
// ("a|b"+"c" and "a"+"b|c" would be the same string).
func TestLauncherInputVersionSeparatesFields(t *testing.T) {
	first := launcherInputVersion("1.20.1|extra", "artifact", "", "/instances/a")
	second := launcherInputVersion("1.20.1", "artifact|extra", "", "/instances/a")
	if first == second {
		t.Fatal("launcher input version is not field-separated")
	}
}

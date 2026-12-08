package service
import("encoding/json";"testing")
func TestIndependentBuildVersionBindsSnapshotBytes(t *testing.T){
 a:=BuildTaskPayload{PackID:"pack-1",PackVersionID:"version-1",ExportDirName:"export",LockSnapshot:json.RawMessage(`{"v":1}`)}
 b:=a;b.LockSnapshot=json.RawMessage(`{"v":2}`)
 if buildInputVersion(&a)==buildInputVersion(&b){t.Fatal("different snapshot bytes of equal length share the same build input version")}
}
func TestIndependentBuildVersionBindsPackVersion(t *testing.T){
 a:=BuildTaskPayload{PackID:"pack-1",PackVersionID:"version-1",ExportDirName:"export"};b:=a;b.PackVersionID="version-2"
 if buildInputVersion(&a)==buildInputVersion(&b){t.Fatal("different pack version IDs share the same build input version")}
}

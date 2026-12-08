package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/blobstore"
	"mpackstation/internal/platform"
)

const vcsDiffMaxBytes = 256 << 10

type VCSFileDiff struct {
	Path  string `json:"path"`
	Patch string `json:"patch"`
}

// PreviewVCSFileDiff reads one changed path. It neither materializes managed
// snapshots nor stages an untracked file to calculate the patch.
func (a *API) PreviewVCSFileDiff(ctx context.Context, packID, path string) (VCSFileDiff, error) {
	if resourcefs.ValidatePath(path) != nil || !projectFileWritable(path) {
		return VCSFileDiff{}, ErrInvalidArgument
	}
	dir, err := a.vcsInstanceDir(ctx, packID)
	if err != nil {
		return VCSFileDiff{}, err
	}
	unlock := vcsLockDirectory(dir)
	defer unlock()
	if err := vcsRequireRoot(dir); err != nil {
		return VCSFileDiff{}, err
	}
	raw, err := platform.RunGitPreview(ctx, dir, vcsDiffMaxBytes, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", path)
	if err != nil {
		return VCSFileDiff{}, vcsDiffUnavailable()
	}
	changes, err := parseVCSStatus(raw)
	if err != nil {
		return VCSFileDiff{}, vcsDiffUnavailable()
	}
	for _, change := range changes {
		if change.Path != path {
			continue
		}
		var patch string
		switch change.Status {
		case "??":
			body, err := blobstore.ReadProjectFile(ctx, dir, path, vcsDiffMaxBytes)
			if err != nil || !utf8.Valid(body) || strings.IndexByte(string(body), 0) >= 0 {
				return VCSFileDiff{}, vcsDiffUnavailable()
			}
			patch = untrackedVCSFilePatch(path, string(body))
		default:
			paths := []string{path}
			if change.OldPath != "" {
				paths = append(paths, change.OldPath)
			}
			args := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-color", "HEAD", "--"}
			patch, err = platform.RunGitPreview(ctx, dir, vcsDiffMaxBytes, append(args, paths...)...)
			if err != nil {
				return VCSFileDiff{}, vcsDiffUnavailable()
			}
		}
		if len(patch) > vcsDiffMaxBytes || !utf8.ValidString(patch) {
			return VCSFileDiff{}, vcsDiffUnavailable()
		}
		return VCSFileDiff{Path: path, Patch: patch}, nil
	}
	return VCSFileDiff{}, &DomainError{Status: 404, Code: "vcs_change_not_found", Message: "这项改动已不存在，请刷新改动列表"}
}

func vcsDiffUnavailable() error {
	return &DomainError{Status: 422, Code: "vcs_diff_unavailable", Message: "无法预览这项差异，请检查文件状态或使用 Git 查看"}
}

func untrackedVCSFilePatch(path, body string) string {
	if body == "" {
		return fmt.Sprintf("diff --git a/%s b/%s\nnew file mode 100644\n", path, path)
	}
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	var patch strings.Builder
	fmt.Fprintf(&patch, "--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", path, len(lines))
	for _, line := range lines {
		patch.WriteByte('+')
		patch.WriteString(line)
		patch.WriteByte('\n')
	}
	if !strings.HasSuffix(body, "\n") {
		patch.WriteString("\\ No newline at end of file\n")
	}
	return patch.String()
}

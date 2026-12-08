package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// PackDirectoryOpen reports OS dispatch, not confirmation of a visible window.
type PackDirectoryOpen struct {
	PackID string `json:"packId"`
	Status string `json:"status"`
}

// SetDirectoryOpener supplies a desktop integration boundary. Set before
// serving requests; tests can validate dispatch without opening real windows.
func (a *API) SetDirectoryOpener(opener func(context.Context, string) error) {
	if a != nil && opener != nil {
		a.openDirectory = opener
	}
}

// OpenPackDirectory opens only the selected pack's existing instance directory.
// A missing explicit binding is an error, never a reason to open another folder.
// This action does not create directories, materialize content or change bindings.
func (a *API) OpenPackDirectory(ctx context.Context, packID string) (*PackDirectoryOpen, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	packID = strings.TrimSpace(packID)
	if packID == "" {
		return nil, &DomainError{Status: 400, Code: "bad_request", Message: "packId is required"}
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		if IsNotFound(err) {
			return nil, NotFoundError("pack_not_found", "整合包不存在")
		}
		return nil, err
	}
	dir := strings.TrimSpace(pack.InstanceDir)
	if dir == "" {
		target, err := a.PackRunTarget(ctx, packID)
		if err != nil {
			return nil, err
		}
		dir = target.MinecraftDir
	}
	if !filepath.IsAbs(dir) {
		return nil, &DomainError{Status: 409, Code: "pack_directory_invalid", Message: "整合包目录绑定无效，请重新选择实例目录"}
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, &DomainError{Status: 404, Code: "pack_directory_missing", Message: "整合包目录不存在或不可访问，请检查实例目录", Wrapped: err}
	}
	if err := a.openDirectory(ctx, filepath.Clean(dir)); err != nil {
		return nil, &DomainError{Status: 500, Code: "directory_open_failed", Message: "无法打开文件浏览器，请检查系统设置后重试", Wrapped: err}
	}
	return &PackDirectoryOpen{PackID: packID, Status: "requested"}, nil
}

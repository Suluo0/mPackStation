package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/provider"
	"mpackstation/internal/store"
)

type acquiredModArchive struct {
	Local      bool
	Bytes      []byte
	Location   string
	HashSource *provider.Version
}

// recoverModArchiveByHash selects the exact file whose hash was recorded for
// this member. The version's primary file may be a different loader/variant.
func (a *API) recoverModArchiveByHash(ctx context.Context, mod store.PackModRecord) (acquiredModArchive, error) {
	if !validHash(strings.ToLower(mod.SHA1), 40) {
		return acquiredModArchive{}, fmt.Errorf("缺少可反查的 SHA-1")
	}
	ad, err := a.p5Adapter(string(provider.Modrinth))
	if err != nil {
		return acquiredModArchive{}, err
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	v, err := ad.VersionByFileHash(lookupCtx, mod.SHA1)
	cancel()
	if err != nil {
		return acquiredModArchive{}, err
	}
	if v.ProjectID == "" || v.ID == "" {
		return acquiredModArchive{}, fmt.Errorf("哈希反查未返回精确平台身份")
	}
	if mod.Source == string(provider.Modrinth) && ((mod.ProjectID != "" && mod.ProjectID != v.ProjectID) || (mod.VersionID != "" && mod.VersionID != v.ID)) {
		return acquiredModArchive{}, fmt.Errorf("哈希反查与已选平台版本不一致")
	}
	for _, file := range v.Files {
		if !strings.EqualFold(file.SHA1, mod.SHA1) {
			continue
		}
		if !provider.IsDirectDownloadURL(file.DownloadURL) || file.Size > modContentMaxJarBytes {
			return acquiredModArchive{}, fmt.Errorf("精确文件地址或大小无效")
		}
		if a.directDownloader == nil {
			return acquiredModArchive{}, fmt.Errorf("direct provider downloader is not configured")
		}
		dl, err := a.directDownloader.Download(ctx, file.DownloadURL)
		if err != nil {
			return acquiredModArchive{}, err
		}
		_, _, sha512, err := validateMeasuredDownload(mod.SHA1, file.SHA256, dl.Content)
		if err != nil || (file.SHA512 != "" && !strings.EqualFold(file.SHA512, sha512)) || (file.Size > 0 && file.Size != int64(len(dl.Content))) {
			return acquiredModArchive{}, fmt.Errorf("反查下载文件的实测哈希或大小不匹配")
		}
		return acquiredModArchive{Bytes: dl.Content, Location: file.DownloadURL, HashSource: &v}, nil
	}
	return acquiredModArchive{}, fmt.Errorf("反查版本不包含选中 SHA-1 的文件")
}

// restoreRecoveredModArchive runs after hash and declared identity validation,
// before the short metadata transaction. No bytes are overwritten in the instance.
func (a *API) restoreRecoveredModArchive(ctx context.Context, mod store.PackModRecord, data []byte) error {
	pack, err := a.repo.GetPack(ctx, mod.PackID)
	if err != nil {
		return err
	}
	if pack.InstanceDir == "" {
		return fmt.Errorf("恢复模组文件需要先绑定实例目录")
	}
	directory := a.packModsDir(ctx, mod.PackID, pack.Name)
	if directory == "" {
		return fmt.Errorf("绑定实例的模组目录不可用")
	}
	_, err = blobstore.PublishMissingFile(ctx, directory, mod.FileName, data)
	return err
}

package service

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"mpackstation/internal/store"
)

// readInstanceModArchive reads only the selected file inside this pack's mods
// directory. Local bytes obey the same size and measured hash rules as downloads.
func (a *API) readInstanceModArchive(ctx context.Context, mod store.PackModRecord) ([]byte, error) {
	file, err := a.openInstanceModArchive(ctx, mod)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > modContentMaxJarBytes {
		if err == nil {
			err = fmt.Errorf("模组文件无效或超过 200 MB 限制")
		}
		return nil, err
	}
	data := make([]byte, int(info.Size()))
	_, err = io.ReadFull(file, data)
	if err != nil {
		return nil, fmt.Errorf("读取模组文件失败")
	}
	var extra [1]byte
	if n, err := file.Read(extra[:]); n != 0 || err != io.EOF {
		return nil, fmt.Errorf("读取期间模组文件发生变化")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, _, _, err := validateMeasuredDownload(mod.SHA1, "", data); err != nil {
		return nil, fmt.Errorf("本地模组文件校验不匹配")
	}
	return data, nil
}

// openInstanceModArchive confines reads to the selected pack's mods directory.
// The caller owns the returned file and verifies its selected content hash.
func (a *API) openInstanceModArchive(ctx context.Context, mod store.PackModRecord) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := mod.FileName
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:`) {
		return nil, fmt.Errorf("模组文件名不合法")
	}
	pack, err := a.repo.GetPack(ctx, mod.PackID)
	if err != nil {
		return nil, err
	}
	dir := a.packModsDir(ctx, mod.PackID, pack.Name)
	if dir == "" {
		return nil, fmt.Errorf("实例模组目录不可用")
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("实例模组目录不可读取")
	}
	filePath, err := filepath.EvalSymlinks(filepath.Join(dir, name))
	if err != nil {
		return nil, fmt.Errorf("实例中缺少该模组文件")
	}
	rel, err := filepath.Rel(root, filePath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, fmt.Errorf("模组文件超出实例目录")
	}
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("模组文件不可读取")
	}
	const maxBytes = modContentMaxJarBytes
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxBytes {
		file.Close()
		return nil, fmt.Errorf("模组文件无效或超过 200 MB 限制")
	}
	return file, nil
}

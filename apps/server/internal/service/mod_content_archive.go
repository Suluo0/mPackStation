package service

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"os"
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
	sum := sha1.Sum(data)
	if mod.SHA1 != "" && !strings.EqualFold(mod.SHA1, hex.EncodeToString(sum[:])) {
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
	return openModInDir(dir, name)
}

func openModInDir(dir, name string) (*os.File, error) {
	if dir == "" || name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:`) {
		return nil, ErrJarInvalid
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("实例模组目录不可读取")
	}
	defer root.Close()
	return openModAt(root, name)
}

// Use a pinned parent directory for batch reads. Root.Open confines symlink
// traversal to the selected directory even during a concurrent rename.
func openModAt(root *os.Root, name string) (*os.File, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\:") {
		return nil, ErrJarInvalid
	}
	file, err := root.Open(name)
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

package provider

import (
	"context"
	"crypto/sha1" //nolint:gosec // 清单校验用，非安全用途，且必须与 mrpack 清单里的算法一致
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// maxDirectBytes 与平台管道的单文件上限保持一致（HTTPAdapter.Download 同样
// 是 200MB），避免两条通路对「多大的文件算过大」给出不同答案。
const maxDirectBytes = 200 * 1024 * 1024

// IsDirectDownloadURL 判断一个地址是不是「本身即文件位置」的直链。
//
// 直链的意义：地址里已经含了取回文件所需的全部信息，既不需要平台元数据，
// 也不需要凭据。整合包清单里 CurseForge CDN（mediafilez / edge.forgecdn.net）
// 给的就是这种地址——pakku 一类工具导出 mrpack 时，凡是在 Modrinth 上没有
// 对应版本、只能从 CurseForge 拿的模组，落到清单里就只剩一条 CDN 直链。
func IsDirectDownloadURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// DirectDownload 按清单给出的地址直接取回文件，并就地算出哈希。
//
// 与 HTTPAdapter.Download 的分工：
//   - 那条路要先拿平台元数据（projectID/versionID → 版本信息 → primary file），
//     因此依赖平台 API，CurseForge 一侧还依赖 API key；
//   - 这条路把 URL 当文件位置用，是清单里「没有平台身份、只有 CDN 直链」
//     那一类条目的通路。校验交给调用方（清单自带 sha1）。
func DirectDownload(ctx context.Context, client *http.Client, rawURL string) (DownloadResult, error) {
	if !IsDirectDownloadURL(rawURL) {
		return DownloadResult{}, fmt.Errorf("not a direct download url: %q", rawURL)
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(rawURL), nil)
	if err != nil {
		return DownloadResult{}, fmt.Errorf("%w: build download request: %v", ErrUnavailable, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		// 同样带上底层原因，见 HTTPAdapter.call 的说明。
		return DownloadResult{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return DownloadResult{}, fmt.Errorf("direct download returned HTTP %d", resp.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(resp.Body, maxDirectBytes+1))
	if err != nil {
		return DownloadResult{}, fmt.Errorf("%w: read body: %v", ErrUnavailable, err)
	}
	if len(content) > maxDirectBytes {
		return DownloadResult{}, fmt.Errorf("direct download exceeds %d MB limit", maxDirectBytes/(1024*1024))
	}
	sum1 := sha1.Sum(content)
	sum256 := sha256.Sum256(content)
	return DownloadResult{
		FileName:    directFileName(rawURL),
		DownloadURL: strings.TrimSpace(rawURL),
		SHA1:        hex.EncodeToString(sum1[:]),
		SHA256:      hex.EncodeToString(sum256[:]),
		Size:        int64(len(content)),
		Content:     content,
	}, nil
}

// directFileName 从地址末段取文件名。清单里 Modrinth 的地址带 %2B 一类转义
// （如 `anvilcraft-1.1.2%2Bsnapshot.jar`），落盘前要还原成 `+`。
func directFileName(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	name := path.Base(u.Path)
	if decoded, derr := url.PathUnescape(name); derr == nil {
		name = decoded
	}
	switch name {
	case "", ".", "/", "..":
		return ""
	}
	return name
}

package provider

import (
	"bytes"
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
	return NewDirectDownloadExecutor(URLPolicy{}, client).Download(ctx, rawURL)
}

// DirectDownloadExecutor is the explicit policy-bearing execution port for
// application services. It keeps HTTP policy inside provider while allowing
// tests to supply a deliberate local-network policy.
type DirectDownloadExecutor struct {
	policy URLPolicy
	client *http.Client
}

func NewDirectDownloadExecutor(policy URLPolicy, client *http.Client) *DirectDownloadExecutor {
	return &DirectDownloadExecutor{policy: policy, client: client}
}

func (d *DirectDownloadExecutor) Download(ctx context.Context, rawURL string) (DownloadResult, error) {
	var content bytes.Buffer
	receipt, err := d.DownloadTo(ctx, rawURL, &content)
	if err != nil {
		return DownloadResult{}, err
	}
	return DownloadResult{FileName: receipt.FileName, DownloadURL: receipt.URL, SHA1: receipt.SHA1, SHA256: receipt.SHA256, Size: receipt.Size, Content: content.Bytes()}, nil
}

func (d *DirectDownloadExecutor) DownloadTo(ctx context.Context, rawURL string, dst io.Writer) (DownloadReceipt, error) {
	if d == nil {
		return DownloadReceipt{}, fmt.Errorf("direct download executor is nil")
	}
	return DirectDownloadTo(ctx, d.client, d.policy, rawURL, dst)
}

// DirectDownloadTo streams an untrusted manifest URL to the caller-owned
// staging writer and returns a receipt. The caller must discard its staging
// object whenever this method returns an error.
func DirectDownloadTo(ctx context.Context, client *http.Client, policy URLPolicy, rawURL string, dst io.Writer) (DownloadReceipt, error) {
	if !IsDirectDownloadURL(rawURL) {
		return DownloadReceipt{}, fmt.Errorf("not a direct download url: %q", rawURL)
	}
	if dst == nil {
		return DownloadReceipt{}, fmt.Errorf("download destination is nil")
	}
	if err := policy.Validate(rawURL); err != nil {
		return DownloadReceipt{}, err
	}
	if client == nil {
		client = DownloadClient()
	}
	client = policy.HTTPClient(10*time.Minute, client)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(rawURL), nil)
	if err != nil {
		return DownloadReceipt{}, fmt.Errorf("%w: build download request: %v", ErrUnavailable, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		// 同样带上底层原因，见 HTTPAdapter.call 的说明。
		return DownloadReceipt{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return DownloadReceipt{}, fmt.Errorf("direct download returned HTTP %d", resp.StatusCode)
	}
	sum1, sum256 := sha1.New(), sha256.New()
	limited := io.LimitReader(resp.Body, maxDirectBytes+1)
	written, err := io.Copy(io.MultiWriter(dst, sum1, sum256), limited)
	if err != nil {
		return DownloadReceipt{}, fmt.Errorf("%w: stream body: %v", ErrUnavailable, err)
	}
	if written > maxDirectBytes {
		return DownloadReceipt{}, fmt.Errorf("direct download exceeds %d MB limit", maxDirectBytes/(1024*1024))
	}
	return DownloadReceipt{FileName: directFileName(rawURL), URL: strings.TrimSpace(rawURL), SHA1: hex.EncodeToString(sum1.Sum(nil)), SHA256: hex.EncodeToString(sum256.Sum(nil)), Size: written}, nil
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

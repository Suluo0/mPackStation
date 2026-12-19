// Package provider contains the only boundary for external mod platforms.
// Platform-specific response shapes never leave this package.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
)

var (
	ErrNotFound     = errors.New("provider resource not found")
	ErrRateLimited  = errors.New("provider rate limited")
	ErrUnauthorized = errors.New("provider unauthorized")
	ErrUnavailable  = errors.New("provider unavailable")
)

type Name string

const (
	CurseForge Name = "curseforge"
	Modrinth   Name = "modrinth"
)

type SearchRequest struct {
	Query, MCVersion, Loader, Cursor string
	Limit                            int
}
type SearchResult struct {
	Items      []Project `json:"items"`
	NextCursor string    `json:"nextCursor"`
	Total      int       `json:"total"`
}
type Project struct {
	ID        string `json:"id"`
	Slug      string `json:"slug,omitempty"`
	Name      string `json:"name"`
	Summary   string `json:"summary,omitempty"`
	IconURL   string `json:"iconUrl,omitempty"`
	Downloads int64  `json:"downloads"`
	// Loaders 是该模组声明支持的加载器(小写, 如 fabric/neoforge/quilt)。
	// 平台没给就为空 —— 空表示「未知」, 不表示「一个都不支持」, 判定时不得当否定证据。
	//
	// 为什么要单独带出来: 「支持某个 MC 版本」与「支持某个加载器」是两个独立维度。
	// Mekanism 支持 1.21.1, 但 loaders 只有 forge/neoforge —— 只看 MC 版本会
	// 把装不进 Fabric 包的模组当成可选项摆在用户面前。
	Loaders []string `json:"loaders,omitempty"`
}
type Version struct {
	ID            string   `json:"id"`
	ProjectID     string   `json:"projectId,omitempty"`
	Name          string   `json:"name,omitempty"`
	VersionNumber string   `json:"versionNumber,omitempty"`
	GameVersions  []string `json:"gameVersions,omitempty"`
	Loaders       []string `json:"loaders,omitempty"`
	// DatePublished is RFC3339 when the provider reports it; versions are
	// returned newest-first so "the first compatible entry" is the latest.
	DatePublished string       `json:"datePublished,omitempty"`
	Files         []File       `json:"files,omitempty"`
	Dependencies  []Dependency `json:"dependencies,omitempty"`
}
type File struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DownloadURL string `json:"downloadUrl"`
	SHA1        string `json:"sha1"`
	SHA256      string `json:"sha256"`
	// SHA512 只有 Modrinth 提供（GET /v2/project/{id}/version 的 files[].hashes
	// 实测返回 {sha1, sha512}）。它是 .mrpack manifest 的必填哈希，此前被解析器
	// 直接丢掉，导致装配出来的 manifest 里 sha512 恒为空串，Prism 一类严格读方会拒。
	SHA512 string `json:"sha512"`
	// MD5 单独放：CurseForge 的 hashAlgo 里 2 是 MD5（1=Sha1、2=Md5），
	// 它**不是** SHA-256。以前把它塞进 SHA256 字段，于是每个 CF 模组都带着
	// 一个 32 位的假 SHA-256 —— 下载后按 SHA-256 复核必然不等，
	// 添加一律以 invalid_sha1 收场（表现为「CF 模组全都装不上」）。
	MD5     string `json:"md5"`
	Size    int64  `json:"size"`
	Primary bool   `json:"primary"`
}

// UnmarshalJSON normalizes the string and numeric identifiers and the
// provider-specific file length/hash representations used by CF and MR.
func (f *File) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID          json.RawMessage `json:"id"`
		Name        string          `json:"name"`
		DisplayName string          `json:"displayName"`
		FileName    string          `json:"filename"`
		DownloadURL string          `json:"downloadUrl"`
		URL         string          `json:"url"`
		SHA1        string          `json:"sha1"`
		SHA256      string          `json:"sha256"`
		SHA512      string          `json:"sha512"`
		MD5         string          `json:"md5"`
		Size        int64           `json:"size"`
		FileLength  int64           `json:"fileLength"`
		Primary     bool            `json:"primary"`
		Hashes      json.RawMessage `json:"hashes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	id, err := normalizeID(raw.ID)
	if err != nil {
		return err
	}
	name := raw.Name
	if name == "" {
		name = raw.DisplayName
	}
	if name == "" {
		name = raw.FileName
	}
	url := raw.DownloadURL
	if url == "" {
		url = raw.URL
	}
	size := raw.Size
	if size == 0 {
		size = raw.FileLength
	}
	sha1, sha256, sha512, md5 := raw.SHA1, raw.SHA256, raw.SHA512, raw.MD5
	// CurseForge: hashes is [{value, algo}]; Modrinth: {"sha1": ..., "sha512": ...}.
	// CF 的 algo 枚举是 1=Sha1、2=Md5 —— 没有 SHA-256。algo 2 必须落进 MD5，
	// 不能借道 SHA256，否则下游按 SHA-256 复核时用的是错的算法。
	var cfHashes []struct {
		Value string `json:"value"`
		Algo  int    `json:"algo"`
	}
	if len(raw.Hashes) > 0 && json.Unmarshal(raw.Hashes, &cfHashes) == nil {
		for _, h := range cfHashes {
			switch h.Algo {
			case 1:
				if sha1 == "" {
					sha1 = h.Value
				}
			case 2:
				if md5 == "" {
					md5 = h.Value
				}
			}
		}
	} else if len(raw.Hashes) > 0 {
		var mrHashes struct {
			SHA1   string `json:"sha1"`
			SHA256 string `json:"sha256"`
			SHA512 string `json:"sha512"`
		}
		if json.Unmarshal(raw.Hashes, &mrHashes) == nil {
			if sha1 == "" {
				sha1 = mrHashes.SHA1
			}
			if sha256 == "" {
				sha256 = mrHashes.SHA256
			}
			if sha512 == "" {
				sha512 = mrHashes.SHA512
			}
		}
	}
	f.ID, f.Name, f.DownloadURL, f.SHA1, f.SHA256, f.SHA512, f.MD5, f.Size, f.Primary = id, name, url, sha1, sha256, sha512, md5, size, raw.Primary
	return nil
}

func normalizeID(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var s string
	if raw[0] == '"' {
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", err
		}
		return s, nil
	}
	var n json.Number
	if err := json.Unmarshal(raw, &n); err != nil {
		return "", fmt.Errorf("provider id: %w", err)
	}
	return n.String(), nil
}

type Metadata struct {
	Project      Project
	Version      Version
	Dependencies []Dependency
}
type Dependency struct {
	ProjectID, VersionID, Constraint, Kind, Reason string
}
type DownloadRequest struct{ ProjectID, VersionID string }

// DownloadReceipt describes bytes streamed to caller-owned staging storage.
type DownloadReceipt struct {
	FileName, URL, SHA1, SHA256 string
	Size                        int64
}
type DownloadResult struct {
	ProjectID, VersionID, FileName, DownloadURL, SHA1, SHA256 string
	Size                                                      int64
	Content                                                   []byte
}
type PublishRequest struct {
	ProjectID, VersionID, FilePath, SHA512      string
	Changelog, ReleaseType, GameVersion, Loader string
	FileName                                    string
	FileSize                                    int64
	FileBody                                    io.Reader
}

// PublicationLookup recovers an upload receipt without repeating a remote write.
type PublicationLookup interface {
	FindPublication(context.Context, PublishRequest) (RemoteStatus, error)
}

// PublicationVerifier validates an existing receipt against the original upload.
type PublicationVerifier interface {
	VerifyPublication(context.Context, string, PublishRequest) (RemoteStatus, error)
}

type PublishResult struct{ RemoteID, Status, URL string }
type RemoteStatus struct{ ID, Status, URL, Detail string }

// Adapter is the normalized provider contract used by services.
type Adapter interface {
	Name() Name
	Search(context.Context, SearchRequest) (SearchResult, error)
	Project(context.Context, string) (Project, error)
	Versions(context.Context, string) ([]Version, error)
	Metadata(context.Context, string, string) (Metadata, error)
	// VersionByFileHash 按文件哈希反查版本 —— 存量修复的命脉。
	//
	// 导入链路曾经不落来源身份（source 一律写 local、file_locations 一条不写），
	// 于是库里躺着 189 个「有 SHA-1 但既没有下载地址也没有平台身份」的模组：
	// 批量解析报 Failed to fetch content、构建报 188 个模组无下载地址。
	// 重导一遍能修，但要重新下 1.1GB。按哈希反查则一次 API 就能拿回
	// project / version / 下载直链，存量数据无需重导即可自愈。
	// 平台不支持按哈希反查时返回 ErrNotFound（CurseForge 只认 murmur 指纹）。
	VersionByFileHash(context.Context, string) (Version, error)
	Download(context.Context, DownloadRequest) (DownloadResult, error)
	Publish(context.Context, PublishRequest) (PublishResult, error)
	RemoteStatus(context.Context, string) (RemoteStatus, error)
}

// StreamingDownloader is implemented by adapters that can write downloaded
// bytes directly into caller-owned bounded staging storage.
type StreamingDownloader interface {
	DownloadTo(context.Context, DownloadRequest, io.Writer) (DownloadReceipt, error)
}

// Registry resolves adapters without exposing platform SDK types.
// The map is guarded because provider credentials can be added/removed at
// runtime (settings page) while searches read concurrently.
type Registry struct {
	mu       sync.RWMutex
	adapters map[Name]Adapter
	metadata *metadataPacer
}

func NewRegistry(adapters ...Adapter) *Registry {
	return NewRegistryWithMetadataQPS(0, adapters...)
}

// NewRegistryWithMetadataQPS shares a GET pacing budget across the HTTP adapters,
// including adapters replaced after a credentials update.
func NewRegistryWithMetadataQPS(qps int, adapters ...Adapter) *Registry {
	r := &Registry{adapters: make(map[Name]Adapter, len(adapters))}
	if qps > 0 {
		r.metadata = newMetadataPacer(qps)
	}
	for _, a := range adapters {
		r.Set(a)
	}
	return r
}
func (r *Registry) Get(name string) (Adapter, error) {
	if r == nil {
		return nil, ErrUnavailable
	}
	r.mu.RLock()
	a, ok := r.adapters[Name(name)]
	r.mu.RUnlock()
	if !ok {
		return nil, ErrNotFound
	}
	return a, nil
}

// Set registers or replaces an adapter at runtime (e.g. after the user saves
// a CurseForge key in settings).
func (r *Registry) Set(a Adapter) {
	if r == nil || a == nil {
		return
	}
	if httpAdapter, ok := a.(*HTTPAdapter); ok && r.metadata != nil {
		copy := *httpAdapter
		copy.metadataPacer = r.metadata
		a = &copy
	}
	r.mu.Lock()
	r.adapters[a.Name()] = a
	r.mu.Unlock()
}

// Remove unregisters a provider at runtime (e.g. after the user clears a key).
func (r *Registry) Remove(name Name) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.adapters, name)
	r.mu.Unlock()
}

// List returns every registered adapter. Used by fan-out search; the order is
// deterministic (sorted by provider name) so responses are stable.
func (r *Registry) List() []Adapter {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	out := make([]Adapter, 0, len(r.adapters))
	for _, a := range r.adapters {
		out = append(out, a)
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

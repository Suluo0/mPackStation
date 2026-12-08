package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// HTTPAdapter is a small standard-library adapter for the public CF/MR APIs.
// It is opt-in: callers must provide a base URL (tests commonly use httptest).
type HTTPAdapter struct {
	name           Name
	base           *url.URL
	client         *http.Client
	downloadBase   *http.Client
	token          string
	apiPolicy      URLPolicy
	downloadPolicy URLPolicy
	metadataPacer  *metadataPacer
	metadata       *metadataPolicy
}

func NewHTTPAdapter(name Name, baseURL, token string, client *http.Client) (*HTTPAdapter, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("invalid provider base url")
	}
	return NewHTTPAdapterWithPolicies(name, baseURL, token, client, URLPolicy{AllowedHosts: []string{u.Hostname()}}, URLPolicy{})
}

// NewHTTPAdapterWithPolicy is the explicit policy constructor used by
// composition roots and httptest fixtures. Production should use an allowlist
// only when the upstream host set is known and complete.
func NewHTTPAdapterWithPolicy(name Name, baseURL, token string, client *http.Client, policy URLPolicy) (*HTTPAdapter, error) {
	return NewHTTPAdapterWithPolicies(name, baseURL, token, client, policy, policy)
}

// NewHTTPAdapterWithPolicies keeps the configured provider API origin separate
// from download URLs returned by that API, which are treated as untrusted.
func NewHTTPAdapterWithPolicies(name Name, baseURL, token string, client *http.Client, apiPolicy, downloadPolicy URLPolicy) (*HTTPAdapter, error) {
	u, e := url.Parse(strings.TrimRight(baseURL, "/"))
	if e != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid provider base url")
	}
	if name != CurseForge && name != Modrinth {
		return nil, fmt.Errorf("unsupported provider %q", name)
	}
	timeout := 30 * time.Second
	if client != nil && client.Timeout > 0 {
		timeout = client.Timeout
	}
	if client == nil {
		client = &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()}
	}
	downloadBase := &http.Client{Transport: fileTransferTransport}
	return &HTTPAdapter{name: name, base: u, client: apiPolicy.HTTPClient(timeout, client), downloadBase: downloadBase, token: token, apiPolicy: apiPolicy, downloadPolicy: downloadPolicy, metadata: newMetadataPolicy()}, nil
}
func (h *HTTPAdapter) Name() Name { return h.name }
func (h *HTTPAdapter) call(ctx context.Context, method, path string, q url.Values, out any) error {
	u := *h.base
	u.Path = strings.TrimRight(h.base.Path, "/") + "/" + strings.TrimLeft(path, "/")
	u.RawQuery = q.Encode()
	ctx, cancel := context.WithTimeout(ctx, h.client.Timeout)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if e != nil {
		return e
	}
	if h.token != "" {
		if h.name == CurseForge {
			req.Header.Set("x-api-key", h.token)
		} else {
			req.Header.Set("Authorization", h.token)
		}
	}
	readOnly := method == http.MethodGet
	var cache bool
	if readOnly {
		freshOnly, _ := ctx.Value(metadataFreshOnlyKey{}).(bool)
		cache = !freshOnly && out != nil && len(req.URL.String()) <= 4096
		if cache {
			if err := ctx.Err(); err != nil {
				return err
			}
			if body := h.metadata.get(req.URL.String(), time.Now()); body != nil {
				return decodeMetadata(body, out)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case h.metadata.slots <- struct{}{}:
		}
		defer func() { <-h.metadata.slots }()
	}
	for attempt := 0; ; attempt++ {
		if readOnly {
			if err := h.metadata.wait(ctx); err != nil {
				return err
			}
			if h.metadataPacer != nil {
				if err := h.metadataPacer.wait(ctx); err != nil {
					return err
				}
			}
			if err := h.metadata.blocked(time.Now()); err != nil {
				return err
			}
		}
		response, ttl, err := h.callOnce(req, path, out != nil)
		if errors.Is(err, ErrRateLimited) && readOnly && attempt == 0 {
			continue
		}
		if err != nil || out == nil {
			return err
		}
		if err := decodeMetadata(response, out); err != nil {
			return err
		}
		if cache && ttl > 0 {
			h.metadata.put(req.URL.String(), response, time.Now().Add(ttl))
		}
		return nil
	}
}

func decodeMetadata(data []byte, out any) error {
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode provider response: %w", err)
	}
	return nil
}

func (h *HTTPAdapter) callOnce(req *http.Request, path string, readBody bool) ([]byte, time.Duration, error) {
	start := time.Now()
	resp, err := h.client.Do(req)
	if err != nil {
		// 把底层原因带上：只回 ErrUnavailable 会让「代理挂了」「DNS 失败」
		// 「证书错误」在调用侧看起来一模一样，排障只能靠猜。
		slog.Warn("provider call failed",
			"provider", string(h.name), "method", req.Method, "path", path,
			"duration_ms", time.Since(start).Milliseconds(), "err", err.Error())
		if req.Method == http.MethodGet {
			h.metadata.noteResponse(req.Context(), 0, err)
		}
		return nil, 0, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	// 每次外部调用都留痕（B1）：接口名、状态码、耗时。debug 级，
	// 默认 info 档不刷屏，但排障时把 MPACK_LOG_LEVEL=debug 打开就能看见全貌。
	slog.Debug("provider call",
		"provider", string(h.name), "method", req.Method, "path", path,
		"status", resp.StatusCode, "duration_ms", time.Since(start).Milliseconds())
	if req.Method == http.MethodGet {
		h.metadata.noteResponse(req.Context(), resp.StatusCode, nil)
	}
	if resp.StatusCode == 404 {
		return nil, 0, ErrNotFound
	}
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, 0, ErrUnauthorized
	}
	if resp.StatusCode == 429 {
		if req.Method == http.MethodGet {
			h.metadata.setCooldown(retryAfter(resp.Header.Get("Retry-After"), time.Now()))
		}
		return nil, 0, ErrRateLimited
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		slog.Warn("provider returned non-2xx",
			"provider", string(h.name), "path", path, "status", resp.StatusCode)
		return nil, 0, fmt.Errorf("%w: HTTP %d", ErrUnavailable, resp.StatusCode)
	}
	if !readBody {
		return nil, 0, nil
	}
	const maxMetadataResponse = 8 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadataResponse+1))
	if err != nil {
		return nil, 0, fmt.Errorf("%w: read body: %w", ErrUnavailable, err)
	}
	if len(body) > maxMetadataResponse {
		return nil, 0, fmt.Errorf("%w: provider metadata response exceeds %d bytes", ErrUnavailable, maxMetadataResponse)
	}
	return body, metadataFreshness(resp.Header), nil
}

// cfLoaderType maps a loader name to CurseForge's ModLoaderType enum
// (0=Any 1=Forge 2=Cauldron 3=LiteLoader 4=Fabric 5=Quilt 6=NeoForge).
// Unknown loaders return "" so the filter is simply omitted.
func cfLoaderType(loader string) string {
	switch strings.ToLower(strings.TrimSpace(loader)) {
	case "forge":
		return "1"
	case "fabric":
		return "4"
	case "quilt":
		return "5"
	case "neoforge":
		return "6"
	default:
		return ""
	}
}

// knownLoaders 是 Modrinth 用来标加载器的分类名集合。
//
// 搜索结果的 `categories` 字段是**加载器与普通分类混装**的
// （technology / storage / equipment 和 forge / neoforge 挤在同一个数组里），
// 所以不能整坨当成加载器用，必须与这张表求交。
var knownLoaders = map[string]bool{
	"fabric": true, "forge": true, "neoforge": true, "quilt": true,
	"rift": true, "liteloader": true, "modloader": true,
}

// normalizeLoaderList 规整平台专用的 loaders 数组（去空白、统一小写）。
// 这里**不做白名单求交**：它与混装的 categories 不同，本身就是加载器字段，
// 丢掉不认识的项等于凭空断言「不支持」，那会误伤。
func normalizeLoaderList(v []string) []string {
	out := []string{}
	for _, s := range v {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// pickLoaders 从混合分类里挑出真正的加载器。挑不出就返回空 ——
// 空表示「平台没告诉我们」，调用方必须按未知处理，不能当成「不支持任何加载器」。
func pickLoaders(categories []string) []string {
	out := []string{}
	for _, c := range categories {
		if normalized := strings.ToLower(strings.TrimSpace(c)); knownLoaders[normalized] {
			out = append(out, normalized)
		}
	}
	return out
}

func (h *HTTPAdapter) Search(ctx context.Context, in SearchRequest) (SearchResult, error) {
	// Each platform has its own query vocabulary; build params per provider.
	q := url.Values{}
	path := "/v2/search"
	if h.name == CurseForge {
		// CurseForge: gameId=432 (Minecraft) is mandatory or the API 400s.
		path = "/v1/mods/search"
		q.Set("gameId", "432")
		q.Set("classId", "6") // mods
		q.Set("searchFilter", in.Query)
		if in.Limit > 0 {
			q.Set("pageSize", strconv.Itoa(in.Limit))
		}
		if in.Cursor != "" {
			q.Set("index", in.Cursor)
		}
		if in.MCVersion != "" {
			q.Set("gameVersion", in.MCVersion)
		}
		if lt := cfLoaderType(in.Loader); lt != "" {
			q.Set("modLoaderType", lt)
		}
		q.Set("sortField", "6") // total downloads
		q.Set("sortOrder", "desc")
	} else {
		// Modrinth: query/limit/offset, filters go into JSON facets.
		q.Set("query", in.Query)
		if in.Limit > 0 {
			q.Set("limit", strconv.Itoa(in.Limit))
		}
		if in.Cursor != "" {
			q.Set("offset", in.Cursor)
		}
		facets := [][]string{{"project_type:mod"}}
		if in.MCVersion != "" {
			facets = append(facets, []string{"versions:" + in.MCVersion})
		}
		if in.Loader != "" {
			facets = append(facets, []string{"categories:" + strings.ToLower(in.Loader)})
		}
		if b, e := json.Marshal(facets); e == nil {
			q.Set("facets", string(b))
		}
	}
	var raw struct {
		Hits []struct {
			ProjectID   json.RawMessage `json:"project_id"`
			ID          json.RawMessage `json:"id"`
			Slug        string          `json:"slug"`
			Title       string          `json:"title"`
			Name        string          `json:"name"`
			Description string          `json:"description"`
			IconURL     string          `json:"icon_url"`
			Downloads   int64           `json:"downloads"`
			Categories  flexStringSlice `json:"categories"`
		} `json:"hits"`
		Data []struct {
			ID      json.RawMessage `json:"id"`
			Name    string          `json:"name"`
			Slug    string          `json:"slug"`
			Summary string          `json:"summary"`
			Logo    struct {
				ThumbnailURL string `json:"thumbnailUrl"`
				URL          string `json:"url"`
			} `json:"logo"`
			Downloads int64 `json:"downloads"`
			// CurseForge 搜索结果的分类同样装在 categories 里（对象数组）。
			// 以前这个字段整个没解析 —— CF 命中项的 Loaders 恒为空，于是
			// 「一键加装」永远判定它装不进当前包，全被扔进降级区。
			Categories    flexStringSlice `json:"categories"`
			DownloadCount int64           `json:"downloadCount"`
		} `json:"data"`
		Pagination struct {
			Total         int `json:"total"`
			TotalCount    int `json:"totalCount"`
			Offset, Limit int
		} `json:"pagination"`
	}
	if e := h.call(ctx, "GET", path, q, &raw); e != nil {
		return SearchResult{}, e
	}
	out := SearchResult{}
	for _, x := range raw.Hits {
		id, e := normalizeID(x.ProjectID)
		if e != nil || id == "" {
			id, e = normalizeID(x.ID)
		}
		if e != nil {
			return SearchResult{}, fmt.Errorf("decode provider project id: %w", e)
		}
		name := x.Title
		if name == "" {
			name = x.Name
		}
		out.Items = append(out.Items, Project{ID: id, Slug: x.Slug, Name: name, Summary: x.Description, IconURL: x.IconURL, Downloads: x.Downloads, Loaders: pickLoaders(x.Categories)})
	}
	for _, x := range raw.Data {
		id, e := normalizeID(x.ID)
		if e != nil {
			return SearchResult{}, fmt.Errorf("decode provider project id: %w", e)
		}
		name := x.Name
		downloads := x.Downloads
		if downloads == 0 {
			downloads = x.DownloadCount
		}
		icon := x.Logo.ThumbnailURL
		if icon == "" {
			icon = x.Logo.URL
		}
		out.Items = append(out.Items, Project{ID: id, Slug: x.Slug, Name: name, Summary: x.Summary, IconURL: icon, Downloads: downloads, Loaders: pickLoaders(x.Categories)})
	}
	out.Total = raw.Pagination.Total
	if out.Total == 0 {
		out.Total = raw.Pagination.TotalCount
	}
	if out.Total == 0 {
		out.Total = len(out.Items)
	}
	return out, nil
}
func (h *HTTPAdapter) Project(ctx context.Context, id string) (Project, error) {
	path := "/v2/project/" + url.PathEscape(id)
	if h.name == CurseForge {
		path = "/v1/mods/" + url.PathEscape(id)
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	var raw json.RawMessage
	if e := h.call(ctx, "GET", path, nil, &raw); e != nil {
		return Project{}, e
	}
	if e := json.Unmarshal(raw, &envelope); e == nil && len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		raw = envelope.Data
	}
	var x struct {
		ID          json.RawMessage `json:"id"`
		Slug        string          `json:"slug"`
		Title       string          `json:"title"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Summary     string          `json:"summary"`
		IconURL     string          `json:"icon_url"`
		Logo        struct {
			ThumbnailURL string `json:"thumbnailUrl"`
			URL          string `json:"url"`
		} `json:"logo"`
		Downloads     int64 `json:"downloads"`
		DownloadCount int64 `json:"downloadCount"`
		// Modrinth 的项目详情里加载器在专用的 `loaders` 字段(不是混装的 categories)，
		// 这里必须解析出来 —— 模组搜索的「按 slug 直取」走的就是这个接口，
		// 拿不到加载器就没法判断它到底装不装得进当前包。
		Loaders    []string        `json:"loaders"`
		Categories flexStringSlice `json:"categories"`
	}
	if e := json.Unmarshal(raw, &x); e != nil {
		return Project{}, fmt.Errorf("decode project (%s, id %s): %w", h.name, id, e)
	}
	loaders := normalizeLoaderList(x.Loaders)
	if len(loaders) == 0 {
		// 兜底：某些响应只给混装的 categories，那就求交挑出来。
		loaders = pickLoaders(x.Categories)
	}
	name := x.Title
	if name == "" {
		name = x.Name
	}
	summary := x.Description
	if summary == "" {
		summary = x.Summary
	}
	icon := x.IconURL
	if icon == "" {
		icon = x.Logo.ThumbnailURL
	}
	if icon == "" {
		icon = x.Logo.URL
	}
	downloads := x.Downloads
	if downloads == 0 {
		downloads = x.DownloadCount
	}
	return Project{ID: id, Slug: x.Slug, Name: name, Summary: summary, IconURL: icon, Downloads: downloads, Loaders: loaders}, nil
}

// versionWire 是「一个版本」在两家平台上的并集字段视图（Modrinth 的 snake_case
// 与 CurseForge 的 camelCase 混在一处），解码后在 toVersion 里归一成领域类型。
/* flexString 接收「可能是字符串也可能是数字」的字段。

CurseForge 与 Modrinth 对同一语义的字段并不一致：CF 的 dependency.relationType
是数字枚举（1=embedded / 2=optional / 3=required / 4=tool / 5=incompatible /
6=include），Modrinth 的 dependency_type 是字符串。写死成 string 时，CF 的响应
会在 json.Unmarshal 阶段直接炸掉 —— 表现是「搜索能出结果、点进去报 500」，
而错误信息里只有一句 unmarshal 失败，看不出是哪个 provider 的哪个字段。
这里按「两种都收、都归一成字符串」处理，避免整条响应因一个非关键字段而全废。*/
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	if s != "" && s[0] == '"' {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*f = flexString(v)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		// 既不是字符串也不是数字：保留原文，别把整条响应废掉。
		*f = flexString(s)
		return nil
	}
	*f = flexString(n.String())
	return nil
}

func (f flexString) String() string { return string(f) }

// flexStringSlice 接收「元素可能是字符串、也可能是对象」的数组。
//
// CurseForge 的项目详情里 categories 是对象数组（{id, name, slug, ...}），
// Modrinth 的是字符串数组（["forge","neoforge"]）。写死成 []string 时 CF 的
// 响应会在解码阶段整条炸掉 —— 表现是「版本列表能出、点添加才 500」，
// 因为添加那条路要额外回查项目详情。这里两种形状都收，取 slug / name 兜底。
type flexStringSlice []string

func (f *flexStringSlice) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = nil
		return nil
	}
	var plain []string
	if err := json.Unmarshal(b, &plain); err == nil {
		*f = flexStringSlice(plain)
		return nil
	}
	// 对象里的字段同样可能是数字（CF 的 category.id 就是），所以用
	// flexString 逐个收，别再因为一个 id 是数字把整条丢掉。
	var objs []struct {
		Slug flexString `json:"slug"`
		Name flexString `json:"name"`
		ID   flexString `json:"id"`
	}
	if err := json.Unmarshal(b, &objs); err != nil {
		// 形状都认不出来：宁可丢掉这个字段，也不要废掉整条响应。
		*f = nil
		return nil
	}
	out := make([]string, 0, len(objs))
	for _, o := range objs {
		switch {
		case o.Slug.String() != "":
			out = append(out, o.Slug.String())
		case o.Name.String() != "":
			out = append(out, o.Name.String())
		case o.ID.String() != "":
			out = append(out, o.ID.String())
		}
		// 对象形态下 CF 的分类名（如 "Fabric"）与加载器同名，
		// pickLoaders 用的是小写求交，slug 与 name 两种取值都能命中。
	}
	*f = flexStringSlice(out)
	return nil
}

type versionWire struct {
	ID             json.RawMessage `json:"id"`
	ProjectID      string          `json:"project_id"`
	ProjectIDCamel string          `json:"projectId"`
	Name           string          `json:"name"`
	DisplayName    string          `json:"displayName"`
	VersionNumber  string          `json:"version_number"`
	GameVersions   []string        `json:"game_versions"`
	GameVersionsCF []string        `json:"gameVersions"`
	Loaders        []string        `json:"loaders"`
	Files          []File          `json:"files"`
	DownloadURL    string          `json:"downloadUrl"`
	FileName       string          `json:"fileName"`
	FileLength     int64           `json:"fileLength"`
	Hashes         []struct {
		Value string `json:"value"`
		Algo  int    `json:"algo"`
	} `json:"hashes"`
	Dependencies []struct {
		ProjectID      string     `json:"project_id"`
		ProjectIDCamel string     `json:"projectId"`
		VersionID      string     `json:"version_id"`
		VersionIDCamel string     `json:"versionId"`
		Kind           string     `json:"dependency_type"`
		Relation       flexString `json:"relationType"`
		Constraint     string     `json:"version_range"`
	} `json:"dependencies"`
	DatePublished string `json:"date_published"` // Modrinth
	FileDate      string `json:"fileDate"`       // CurseForge
}

// toVersion 把线上视图归一成领域 Version。pid 是所属项目 ID：单版本端点的响应里
// 不一定带项目，调用方知道自己是按哪个项目查的。
func (x versionWire) toVersion(pid string) (Version, error) {
	versionID, e := normalizeID(x.ID)
	if e != nil {
		return Version{}, fmt.Errorf("decode provider version id: %w", e)
	}
	name := x.Name
	if name == "" {
		name = x.DisplayName
	}
	gameVersions := x.GameVersions
	loaders := x.Loaders
	if len(gameVersions) == 0 && len(x.GameVersionsCF) > 0 {
		// CurseForge mixes game versions, loader names and side markers
		// ("Client"/"Server") into one array; split them out here.
		for _, gv := range x.GameVersionsCF {
			switch strings.ToLower(gv) {
			case "client", "server":
				// side marker, not a game version
			case "forge", "neoforge", "fabric", "quilt", "liteloader", "cauldron":
				loaders = append(loaders, gv)
			default:
				gameVersions = append(gameVersions, gv)
			}
		}
	}
	files := x.Files
	if len(files) == 0 && (x.DownloadURL != "" || x.FileName != "") {
		files = []File{{Name: x.FileName, DownloadURL: x.DownloadURL, Size: x.FileLength, Primary: true}}
		for _, hash := range x.Hashes {
			switch hash.Algo {
			case 1:
				files[0].SHA1 = hash.Value
			case 2:
				// CurseForge 的 algo 2 是 MD5，不是 SHA-256。
				files[0].MD5 = hash.Value
			}
		}
	}
	deps := make([]Dependency, 0, len(x.Dependencies))
	for _, d := range x.Dependencies {
		depPID := d.ProjectID
		if depPID == "" {
			depPID = d.ProjectIDCamel
		}
		depVID := d.VersionID
		if depVID == "" {
			depVID = d.VersionIDCamel
		}
		kind := d.Kind
		if kind == "" {
			kind = d.Relation.String()
		}
		deps = append(deps, Dependency{ProjectID: depPID, VersionID: depVID, Constraint: d.Constraint, Kind: kind, Reason: "provider dependency"})
	}
	date := x.DatePublished
	if date == "" {
		date = x.FileDate
	}
	if t, e := time.Parse(time.RFC3339, date); e == nil {
		date = t.UTC().Format(time.RFC3339)
	}
	return Version{ID: versionID, ProjectID: pid, Name: name, VersionNumber: x.VersionNumber, GameVersions: gameVersions, Loaders: loaders, DatePublished: date, Files: files, Dependencies: deps}, nil
}

func (h *HTTPAdapter) Versions(ctx context.Context, id string) ([]Version, error) {
	var payload json.RawMessage
	path := "/v2/project/" + url.PathEscape(id) + "/version"
	if h.name == CurseForge {
		path = "/v1/mods/" + url.PathEscape(id) + "/files"
	}
	if e := h.call(ctx, "GET", path, nil, &payload); e != nil {
		return nil, e
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if e := json.Unmarshal(payload, &envelope); e == nil && len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		payload = envelope.Data
	}
	var raw []versionWire
	if e := json.Unmarshal(payload, &raw); e != nil {
		return nil, fmt.Errorf("decode versions (%s %s, project %s): %w", h.name, path, id, e)
	}
	out := make([]Version, 0, len(raw))
	for _, x := range raw {
		v, ve := x.toVersion(id)
		if ve != nil {
			// 单个版本解析不出来不该废掉整个列表 —— 记下来，跳过它。
			slog.Warn("skip undecodable provider version",
				"provider", string(h.name), "project", id, "err", ve)
			continue
		}
		out = append(out, v)
	}
	// Providers do not guarantee order (CurseForge files come oldest-first).
	// Normalize to newest-first so the default "first compatible" pick is the
	// latest version; entries without a date sink to the end, original order
	// preserved within ties.
	dates := make([]time.Time, len(out))
	for i, v := range out {
		dates[i], _ = time.Parse(time.RFC3339, v.DatePublished)
	}
	sort.SliceStable(out, func(i, j int) bool { return dates[i].After(dates[j]) })
	return out, nil
}

// versionByID 按版本 ID 直取单个版本（Modrinth: GET /v2/version/{id}）。
func (h *HTTPAdapter) versionByID(ctx context.Context, pid, vid string) (Version, error) {
	var payload json.RawMessage
	if e := h.call(ctx, "GET", "/v2/version/"+url.PathEscape(vid), nil, &payload); e != nil {
		return Version{}, e
	}
	var x versionWire
	if e := json.Unmarshal(payload, &x); e != nil {
		return Version{}, fmt.Errorf("decode version: %w", e)
	}
	return x.toVersion(pid)
}

// versionFor 取「要下载的那个版本」：能按 ID 直取就直取（一次小响应），否则退回
// 列出项目全部版本再筛（CurseForge 只有这条路）。
//
// 之前 Download 一律走 Metadata → Versions(项目)：大项目一次响应能到 12MB+
// （BiomesOPlenty 实测 12.9MB），会被 call() 里 8MB 的读上限截断成非法 JSON，
// 下载直接失败。按 ID 直取既绕开这个坑，也把导入 132 个模组的调用量减半。
func (h *HTTPAdapter) versionFor(ctx context.Context, pid, vid string) (Version, error) {
	if h.name == Modrinth && strings.TrimSpace(vid) != "" {
		v, e := h.versionByID(ctx, pid, vid)
		if e == nil {
			return v, nil
		}
		if e != ErrNotFound {
			return Version{}, e
		}
	}
	vs, e := h.Versions(ctx, pid)
	if e != nil {
		return Version{}, e
	}
	for _, v := range vs {
		if vid == "" || v.ID == vid {
			return v, nil
		}
	}
	return Version{}, ErrNotFound
}

// VersionByFileHash 按 SHA-1 反查版本（见 Adapter 接口上的注释：存量修复的命脉）。
//
// Modrinth：GET /v2/version_file/{hash}?algorithm=sha1 → 完整 Version（含 files[].url）。
// CurseForge：指纹接口只认 murmur2，且要 POST 批量；SHA-1 在这里查不了，
// 直接回 ErrNotFound —— 调用侧据此把该模组标成「无法反查」而不是失败。
func (h *HTTPAdapter) VersionByFileHash(ctx context.Context, hash string) (Version, error) {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if hash == "" {
		return Version{}, ErrNotFound
	}
	if h.name != Modrinth {
		slog.Debug("hash lookup unsupported on this provider",
			"provider", string(h.name), "hash", hash)
		return Version{}, ErrNotFound
	}
	var payload json.RawMessage
	// 查询参数必须走 call() 的 q 参数：它是用 url.URL{RawQuery} 拼的，
	// 把 "?algorithm=sha1" 塞进 path 会被当成路径的一部分转义成 %3F，
	// 平台侧看到的是一个不存在的路径 → 404（188 个模组全部查不到就是这么来的）。
	path := "/v2/version_file/" + url.PathEscape(hash)
	q := url.Values{"algorithm": {"sha1"}}
	if e := h.call(ctx, "GET", path, q, &payload); e != nil {
		if errors.Is(e, ErrNotFound) {
			return Version{}, ErrNotFound
		}
		return Version{}, e
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if e := json.Unmarshal(payload, &envelope); e == nil && len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		payload = envelope.Data
	}
	var x versionWire
	if e := json.Unmarshal(payload, &x); e != nil {
		return Version{}, fmt.Errorf("decode version_file (%s?%s): %w", path, q.Encode(), e)
	}
	// 反查响应里自带 project_id，不需要调用方另外传。
	pid := x.ProjectID
	if pid == "" {
		pid = x.ProjectIDCamel
	}
	v, e := x.toVersion(pid)
	if e != nil {
		return Version{}, e
	}
	if v.ProjectID == "" {
		return Version{}, ErrNotFound
	}
	slog.Debug("hash lookup resolved", "provider", string(h.name),
		"hash", hash, "project", v.ProjectID, "version", v.ID)
	return v, nil
}

func (h *HTTPAdapter) Metadata(ctx context.Context, pid, vid string) (Metadata, error) {
	p, e := h.Project(ctx, pid)
	if e != nil {
		return Metadata{}, e
	}
	vs, e := h.Versions(ctx, pid)
	if e != nil {
		return Metadata{}, e
	}
	for _, v := range vs {
		if vid == "" || v.ID == vid {
			return Metadata{Project: p, Version: v, Dependencies: v.Dependencies}, nil
		}
	}
	return Metadata{}, ErrNotFound
}

// fileTransferTransport 给文件传输单独用：长超时 + 放大连接池。
//
// 【不要在这里关 HTTP/2】——记录一次真实的踩坑：
// 曾经为了「让 6 路并发各自建连、不被多路复用挤在一条限速连接上」，在这里写了
// `ForceAttemptHTTP2 = false` + `TLSNextProto = map[...]{}`。结果是灾难性的：
// Go 的 ALPN 仍然协商成 `h2`（这个组合并不会把 h2 从 NextProtos 里摘掉），
// 但空的 TLSNextProto 把 h2 的 handler 拿掉了，于是连接谈成 h2 却没人处理，
// 请求刚写出去连接就断——所有下载稳定复现 `Get "https://cdn.modrinth.com/...": EOF`，
// 而且和走不走代理无关（代理、直连一样炸）。当时误判成「代理并发限流」。
//
// 现在保持默认协议（HTTP/2 开着）。若将来确实需要强制 HTTP/1.1，Go 1.24+ 的正确
// 写法是 `tr.Protocols`（SetHTTP1(true)，别碰 h2），并且必须验证 ALPN 真的变成
// `http/1.1` —— 见 provider 包测试 TestFileTransferTransportCompletesTLSRoundTrip。
//
// 连接池放大：并发下载时默认每主机只留 2 条空闲连接，下一批文件要重新握手。
var fileTransferTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 64
	t.MaxIdleConnsPerHost = 16
	t.IdleConnTimeout = 90 * time.Second
	return t
}()

// DownloadClient 返回「并行拉文件」场景该用的客户端：长超时 + 放大的连接池。
// 导入、解析等需要自己发起文件下载的调用方都应当用它，而不是默认客户端
// （默认客户端总超时只有 30 秒，单个大模组就会被掐断）。
func DownloadClient() *http.Client {
	return (URLPolicy{}).HTTPClient(10*time.Minute, &http.Client{Transport: fileTransferTransport})
}

// downloadClient 返回用于文件传输的客户端：适配器默认客户端只有 30 秒总超时，
// 而单个模组动辄几十上百 MB（实测 Cobblemon 122.8MB、本机到模组 CDN 约 2.4MB/s，
// 需要 50 秒+），用元数据那份超时必然被掐断成 provider unavailable。文件传输用
// 独立的长超时与独立 Transport（见 fileTransferTransport），元数据调用维持原样。
func (h *HTTPAdapter) downloadClient() *http.Client {
	return h.downloadPolicy.HTTPClient(10*time.Minute, h.downloadBase)
}

func (h *HTTPAdapter) Download(ctx context.Context, q DownloadRequest) (DownloadResult, error) {
	ver, e := h.versionFor(ctx, q.ProjectID, q.VersionID)
	if e != nil {
		return DownloadResult{}, e
	}
	var chosen *File
	for i := range ver.Files {
		if ver.Files[i].Primary || len(ver.Files) == 1 {
			chosen = &ver.Files[i]
			break
		}
	}
	if chosen == nil {
		return DownloadResult{}, ErrNotFound
	}
	var content bytes.Buffer
	_, e = h.downloadToURL(ctx, q, chosen, &content)
	if e != nil {
		return DownloadResult{}, e
	}
	slog.Debug("provider downloaded", "provider", string(h.name),
		"project", q.ProjectID, "version", q.VersionID,
		"file", chosen.Name, "bytes", content.Len())
	return DownloadResult{
		ProjectID: q.ProjectID, VersionID: ver.ID,
		FileName: chosen.Name, DownloadURL: chosen.DownloadURL,
		SHA1: chosen.SHA1, SHA256: chosen.SHA256, Size: int64(content.Len()),
		Content: content.Bytes(),
	}, nil
}

// DownloadTo streams selected version bytes to caller-owned staging storage.
// The caller owns cleanup if this method fails after writing any bytes.
func (h *HTTPAdapter) DownloadTo(ctx context.Context, q DownloadRequest, dst io.Writer) (DownloadReceipt, error) {
	ver, err := h.versionFor(ctx, q.ProjectID, q.VersionID)
	if err != nil {
		return DownloadReceipt{}, err
	}
	var chosen *File
	for i := range ver.Files {
		if ver.Files[i].Primary || len(ver.Files) == 1 {
			chosen = &ver.Files[i]
			break
		}
	}
	if chosen == nil {
		return DownloadReceipt{}, ErrNotFound
	}
	return h.downloadToURL(ctx, q, chosen, dst)
}

func (h *HTTPAdapter) downloadToURL(ctx context.Context, q DownloadRequest, file *File, dst io.Writer) (DownloadReceipt, error) {
	if dst == nil {
		return DownloadReceipt{}, fmt.Errorf("download destination is nil")
	}
	receipt, err := DirectDownloadTo(ctx, h.downloadClient(), h.downloadPolicy, file.DownloadURL, dst)
	if err != nil {
		slog.Warn("provider download failed", "provider", string(h.name), "project", q.ProjectID, "version", q.VersionID, "err", err.Error())
		return DownloadReceipt{}, err
	}
	receipt.FileName = file.Name
	return receipt, nil
}

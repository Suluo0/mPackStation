package service

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"mpackstation/internal/store"
)

const modDescriptionMetadataLimit = 256 * 1024

// ModDescription is a best available summary for one selected pack member.
// A null description means the metadata did not declare one; unreadable or
// mismatched local input is an error rather than an empty successful read.
type ModDescription struct {
	PackID      string  `json:"packId"`
	ModID       string  `json:"modId"`
	SHA1        string  `json:"sha1"`
	Description *string `json:"description"`
	Source      string  `json:"source"`
}

type modDescriptionCacheEntry struct {
	description string
	used        uint64
}

type modDescriptionCache struct {
	mu       sync.Mutex
	entries  map[string]modDescriptionCacheEntry
	sequence uint64
}

// GetModDescription reads only the explicitly expanded member. No downloads,
// parse tasks, database mutations or full-pack archive reads are triggered.
// Custom descriptions take precedence over platform summaries and archive data.
func (a *API) GetModDescription(ctx context.Context, packID, modID string) (*ModDescription, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	m, err := a.repo.GetPackModInPack(ctx, packID, modID)
	if err != nil {
		return nil, err
	}
	if m.Status == "removed" {
		return nil, store.ErrNotFound
	}
	result := &ModDescription{PackID: packID, ModID: modID, SHA1: m.SHA1, Source: "none"}
	set := func(text, source string) (*ModDescription, error) {
		if text != "" {
			result.Description = &text
			result.Source = source
		}
		return result, nil
	}
	if m.Description != "" {
		return set(m.Description, "custom")
	}
	if m.ModID == "minecraft" {
		return set("Minecraft 本体（原版物品、配方、进度、结构、群系、语言与纹理）。", "builtin")
	}
	if isPlatformSource(m.Source) && m.ProjectID != "" {
		briefs, err := a.repo.PlatformProjectBriefs(ctx, []string{m.ProjectID})
		if err != nil {
			return nil, err
		}
		if brief, ok := briefs[m.Source+"|"+m.ProjectID]; ok && brief.Description != "" {
			return set(brief.Description, "platform")
		}
	}
	if m.FileName == "" || m.SHA1 == "" {
		return result, nil
	}
	description, err := a.readArchiveDescription(ctx, m)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &DomainError{Status: 422, Code: "mod_description_unavailable", Message: "无法读取模组简介，请检查模组文件后重试", Wrapped: err}
	}
	return set(description, "archive")
}

func (a *API) readArchiveDescription(ctx context.Context, m store.PackModRecord) (string, error) {
	file, err := a.openInstanceModArchive(ctx, m)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%d", m.SHA1, m.ModID, file.Name(), info.Size(), info.ModTime().UnixNano())
	// One lock bounds simultaneous verification/decompression to one archive.
	// The cache holds summaries only, never archive bytes, and is capped at 256.
	c := a.modDescriptions
	if c == nil {
		c = &modDescriptionCache{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c.sequence++
	if cached, ok := c.entries[key]; ok {
		cached.used = c.sequence
		c.entries[key] = cached
		return cached.description, nil
	}
	expected, err := hex.DecodeString(m.SHA1)
	if err != nil || len(expected) != sha1.Size {
		return "", fmt.Errorf("selected archive hash invalid")
	}
	h := sha1.New()
	buffer := make([]byte, 64*1024)
	var read int64
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := file.Read(buffer)
		read += int64(n)
		if read > modContentMaxJarBytes {
			return "", ErrJarTooLarge
		}
		if n > 0 {
			h.Write(buffer[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if read != info.Size() || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), m.SHA1) {
		return "", fmt.Errorf("selected archive hash mismatch")
	}
	zr, err := zip.NewReader(file, info.Size())
	if err != nil {
		return "", ErrJarInvalid
	}
	if len(zr.File) > modContentMaxEntries {
		return "", ErrJarTooManyEntries
	}
	description, err := archiveMetadataDescription(ctx, zr, m.ModID)
	if err != nil {
		return "", err
	}
	after, err := file.Stat()
	if err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return "", fmt.Errorf("archive changed during read")
	}
	if c.entries == nil {
		c.entries = make(map[string]modDescriptionCacheEntry)
	}
	if len(c.entries) >= 256 {
		var oldest string
		var used uint64 = ^uint64(0)
		for k, v := range c.entries {
			if v.used < used {
				oldest = k
				used = v.used
			}
		}
		delete(c.entries, oldest)
	}
	c.entries[key] = modDescriptionCacheEntry{description: description, used: c.sequence}
	return description, nil
}

func archiveMetadataDescription(ctx context.Context, zr *zip.Reader, modID string) (string, error) {
	// Stable loader priority avoids dependency descriptors taking precedence.
	for _, descriptor := range []struct{ path, loader string }{{"META-INF/neoforge.mods.toml", "neoforge"}, {"META-INF/mods.toml", "forge"}, {"fabric.mod.json", "fabric"}, {"quilt.mod.json", "quilt"}} {
		for _, f := range zr.File {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if f.Name != descriptor.path {
				continue
			}
			if f.UncompressedSize64 > modDescriptionMetadataLimit {
				return "", fmt.Errorf("mod metadata too large")
			}
			r, err := f.Open()
			if err != nil {
				return "", err
			}
			data, err := io.ReadAll(io.LimitReader(r, modDescriptionMetadataLimit+1))
			r.Close()
			if err != nil {
				return "", err
			}
			if len(data) > modDescriptionMetadataLimit {
				return "", fmt.Errorf("mod metadata too large")
			}
			meta, err := decodeModMetadata(data, descriptor.loader)
			if err != nil {
				return "", err
			}
			if modID != "" && normalizeDeclaredModID(meta["modid"]) != modID {
				continue
			}
			return briefArchiveDescription(meta["description"]), nil
		}
	}
	return "", nil
}

func briefArchiveDescription(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) > 300 {
		text = string([]rune(text)[:300]) + "…"
	}
	return text
}

var tomlModsSection = regexp.MustCompile(`(?m)^\s*\[\[mods\]\]\s*(?:#.*)?$`)
var tomlNextSection = regexp.MustCompile(`(?m)^\s*\[`)
var tomlDescriptionKey = regexp.MustCompile(`(?m)^[ \t]*description[ \t]*=[ \t]*`)

// decodeModMetadata preserves identity fields and a declared description.
// TOML descriptions are read only from the first mods section, never dependencies.
func decodeModMetadata(data []byte, loader string) (map[string]string, error) {
	meta := map[string]string{"loader": loader, "modid": "", "version": "", "description": ""}
	if loader == "fabric" || loader == "quilt" {
		var raw map[string]any
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, err
		}
		if loader == "quilt" {
			if nested, ok := raw["quilt_loader"].(map[string]any); ok {
				raw = nested
			}
		}
		meta["modid"], _ = raw["id"].(string)
		meta["version"], _ = raw["version"].(string)
		meta["description"], _ = raw["description"].(string)
		if nested, ok := raw["metadata"].(map[string]any); ok && meta["description"] == "" {
			meta["description"], _ = nested["description"].(string)
		}
		if meta["version"] == "" {
			meta["version"] = "unknown"
		}
		return meta, nil
	}
	section := data
	descriptionSource := data
	if match := tomlModsSection.FindIndex(data); match != nil {
		section = data[match[1]:]
		descriptionSource = section
		if next := tomlNextSection.FindIndex(section); next != nil {
			section = section[:next[0]]
		}
	}
	meta["modid"] = extractTomlString(section, `modId\s*=\s*"([^"]+)"`)
	if meta["modid"] == "" {
		meta["modid"] = extractTomlString(section, `modId\s*=\s*'([^']+)'`)
	}
	meta["version"] = extractTomlString(section, `version\s*=\s*"([^"]+)"`)
	if meta["version"] == "" {
		meta["version"] = extractTomlString(section, `version\s*=\s*'([^']+)'`)
	}
	if match := tomlDescriptionKey.FindIndex(section); match != nil {
		meta["description"] = readTomlDescription(string(descriptionSource[match[1]:]))
	}
	return meta, nil
}

func readTomlDescription(value string) string {
	for _, quote := range []string{"'''", `"""`, "'", `"`} {
		if !strings.HasPrefix(value, quote) {
			continue
		}
		body := value[len(quote):]
		end := -1
		for i := 0; i < len(body); i++ {
			if quote[0] == '"' && body[i] == '\\' {
				i++
				continue
			}
			if strings.HasPrefix(body[i:], quote) {
				end = i
				break
			}
			if len(quote) == 1 && (body[i] == '\n' || body[i] == '\r') {
				return ""
			}
		}
		if end < 0 {
			return ""
		}
		body = body[:end]
		if len(quote) == 3 {
			body = strings.TrimPrefix(strings.TrimPrefix(body, "\r\n"), "\n")
		}
		if quote[0] == '\'' {
			return body
		}
		return decodeTomlBasicDescription(body, len(quote) == 3)
	}
	return ""
}

func decodeTomlBasicDescription(body string, multiline bool) string {
	if !utf8.ValidString(body) {
		return ""
	}
	var out strings.Builder
	for i := 0; i < len(body); i++ {
		if body[i] != '\\' {
			if body[i] < 32 && body[i] != '\t' && !(multiline && (body[i] == '\n' || body[i] == '\r')) {
				return ""
			}
			out.WriteByte(body[i])
			continue
		}
		i++
		if i >= len(body) {
			return ""
		}
		switch body[i] {
		case 'b':
			out.WriteByte('\b')
		case 't':
			out.WriteByte('\t')
		case 'n':
			out.WriteByte('\n')
		case 'f':
			out.WriteByte('\f')
		case 'r':
			out.WriteByte('\r')
		case '"', '\\':
			out.WriteByte(body[i])
		case 'u', 'U':
			n := 4
			if body[i] == 'U' {
				n = 8
			}
			if i+n >= len(body) {
				return ""
			}
			v, err := strconv.ParseUint(body[i+1:i+1+n], 16, 32)
			if err != nil || !utf8.ValidRune(rune(v)) {
				return ""
			}
			out.WriteRune(rune(v))
			i += n
		case ' ', '\t', '\r', '\n':
			if !multiline {
				return ""
			}
			start := i
			for i < len(body) && strings.ContainsRune(" \t\r\n", rune(body[i])) {
				i++
			}
			if !strings.ContainsAny(body[start:i], "\r\n") {
				return ""
			}
			i--
		default:
			return ""
		}
	}
	return out.String()
}

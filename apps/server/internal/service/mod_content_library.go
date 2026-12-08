package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// extractDeclaredLibraryContent supports a one-level Jar-in-Jar library wrapper
// with exactly one declared game mod. Ordinary dependencies do not become fake
// mods; the identity comes from the embedded loader descriptor, never its name.
func extractDeclaredLibraryContent(ctx context.Context, outer *zip.Reader) (*ExtractedContent, error) {
	files := make(map[string]*zip.File, len(outer.File))
	for _, f := range outer.File {
		if _, exists := files[f.Name]; exists {
			return nil, fmt.Errorf("duplicate library archive entry: %w", ErrJarInvalid)
		}
		files[f.Name] = f
	}
	manifest, index := files["META-INF/MANIFEST.MF"], files["META-INF/jarjar/metadata.json"]
	if manifest == nil || index == nil {
		return nil, nil
	}
	if manifest.UncompressedSize64 > 64*1024 || index.UncompressedSize64 > 1024*1024 {
		return nil, ErrJarContentTooLarge
	}
	rawManifest, err := readModContentZipEntry(manifest)
	if err != nil {
		return nil, err
	}
	if !isLibraryManifest(rawManifest) {
		return nil, nil
	}
	rawIndex, err := readModContentZipEntry(index)
	if err != nil {
		return nil, err
	}
	var declared struct {
		Jars []struct {
			Path string `json:"path"`
		} `json:"jars"`
	}
	if err := json.Unmarshal(rawIndex, &declared); err != nil || len(declared.Jars) == 0 || len(declared.Jars) > 32 {
		return nil, fmt.Errorf("invalid library archive manifest: %w", ErrJarInvalid)
	}
	seen := map[string]bool{}
	var selected []byte
	var selectedPath string
	var declaredTotal uint64
	for _, entry := range declared.Jars {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p := entry.Path
		if isUnsafeZipPath(p) || !strings.HasPrefix(p, "META-INF/jarjar/") || !strings.HasSuffix(p, ".jar") || seen[p] {
			return nil, fmt.Errorf("invalid embedded library path: %w", ErrJarInvalid)
		}
		seen[p] = true
		f := files[p]
		if f == nil {
			return nil, fmt.Errorf("declared embedded library missing: %w", ErrJarInvalid)
		}
		if f.UncompressedSize64 > modContentMaxEntryBytes || f.UncompressedSize64 > modContentMaxJarBytes-declaredTotal {
			return nil, ErrJarContentTooLarge
		}
		declaredTotal += f.UncompressedSize64
		raw, err := readModContentZipEntry(f)
		if err != nil {
			return nil, err
		}
		nested, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil || len(nested.File) > modContentMaxEntries {
			return nil, fmt.Errorf("invalid embedded library: %w", ErrJarInvalid)
		}
		// Inspect descriptors only until the unique game-mod candidate is known.
		// Full content extraction and icon generation run once for that candidate.
		var identity string
		for _, nf := range nested.File {
			if kind, ok := kindFromPath(nf.Name); !ok || kind != "metadata" {
				continue
			}
			if nf.UncompressedSize64 > 1024*1024 {
				return nil, ErrJarContentTooLarge
			}
			item, ok := classifyAndParse(nf)
			if !ok || item.ParseError != "" {
				return nil, fmt.Errorf("invalid embedded mod descriptor: %w", ErrJarInvalid)
			}
			out := &ExtractedContent{}
			applyMetadata(out, item)
			id := normalizeDeclaredModID(out.ModID)
			if id == "" || (identity != "" && identity != id) {
				return nil, fmt.Errorf("ambiguous embedded mod identity: %w", ErrJarInvalid)
			}
			identity = id
		}
		if identity == "" {
			continue
		}
		if selected != nil {
			return nil, fmt.Errorf("multiple embedded game mods require separate selections: %w", ErrJarInvalid)
		}
		selected, selectedPath = raw, p
	}
	if selected == nil {
		return nil, nil
	}
	out, err := extractModContentArchiveLevel(ctx, bytes.NewReader(selected), int64(len(selected)), false)
	if err != nil {
		return nil, err
	}
	if len(out.Items)+len(out.Recipes)+len(out.Structures)+len(out.Worldgen)+len(out.LootTables)+len(out.Advancements)+len(out.Tags)+len(out.Langs)+len(out.Textures)+len(out.ItemIcons) != 0 {
		// Bundled data needs its own catalog-source and resource precedence.
		// This fallback establishes library identity only, never an apparently
		// successful catalog with embedded content that cannot be resolved.
		return nil, fmt.Errorf("embedded game content requires a separate source: %w", ErrJarInvalid)
	}
	// Archive paths retain the wrapper boundary as verifiable provenance.
	out.Metadata.Path = selectedPath + "!" + out.Metadata.Path
	return out, nil
}

func isLibraryManifest(raw []byte) bool {
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	var unfolded []string
	for _, line := range lines {
		if line == "" {
			break // Named sections cannot override the main manifest attributes.
		}
		if strings.HasPrefix(line, " ") && len(unfolded) > 0 {
			unfolded[len(unfolded)-1] += strings.TrimPrefix(line, " ")
		} else {
			unfolded = append(unfolded, line)
		}
	}
	for _, line := range unfolded {
		key, value, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(key, "FMLModType") {
			return strings.EqualFold(strings.TrimSpace(value), "LIBRARY") || strings.EqualFold(strings.TrimSpace(value), "GAMELIBRARY")
		}
	}
	return false
}

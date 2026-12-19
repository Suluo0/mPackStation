package service

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"mpackstation/internal/store"
)

func (a *API) modMount(ctx context.Context, pack, member string) (*mountedSource, error) {
	b, err := a.repo.SelectedMount(ctx, pack, member)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if curr := a.mounts.active.Load(); curr != nil && curr.catalog.Pack == pack {
		if s := curr.sources[b.Source]; s != nil && s.Digest == b.Digest {
			return s, nil
		}
	}
	mod, err := a.repo.GetPackModInPack(ctx, pack, member)
	if err != nil {
		return nil, err
	}
	if !a.segmentCache().Exists(segmentParser + "/" + b.Digest) {
		run, e := a.repo.GetModContentRunBySHA(ctx, member, mod.SHA1)
		if errors.Is(e, store.ErrNotFound) || (e == nil && (run.Status != "succeeded" || run.PackID != pack)) {
			return nil, nil
		}
		if e != nil {
			return nil, e
		}
	}
	p, err := a.repo.GetPack(ctx, pack)
	if err != nil {
		return nil, err
	}
	return a.mountSource(ctx, b, mod, p.MCVersion, nil, nil, nil)
}

func (s *mountedSource) page(ctx context.Context, kind, cursor, exact string, limit int) ([]ModContentItem, string, int, error) {
	files := s.seg.Files
	if strings.Contains(s.seg.Descriptor, "!") {
		files = []semanticEntry{{Path: s.seg.Descriptor, Kind: "metadata"}}
	}
	selected := make([]int, 0, limit)
	total := 0
	id := func(i int) string { return fmt.Sprintf("mc-%s-%s-%06d", s.Member, s.Digest[:16], i) }
	next := ""
	for i, e := range files {
		if kind != "" && kind != e.Kind {
			continue
		}
		total++
		if cursor != "" && id(i) <= cursor || exact != "" && id(i) != exact {
			continue
		}
		if len(selected) == limit {
			next = id(selected[limit-1])
			continue
		}
		selected = append(selected, i)
	}
	items := make([]ModContentItem, 0, len(selected))
	if len(selected) == 0 {
		return items, next, total, nil
	}
	f, err := s.open()
	if err != nil {
		return nil, "", 0, err
	}
	defer f.Close()
	archive, err := zip.NewReader(f, s.info.Size())
	if err != nil {
		return nil, "", 0, err
	}
	byName := make(map[string]*zip.File, len(archive.File))
	for _, e := range archive.File {
		byName[e.Name] = e
	}
	for _, i := range selected {
		if err := ctx.Err(); err != nil {
			return nil, "", 0, err
		}
		e := files[i]
		var item ContentItem
		if entry := byName[e.Path]; entry != nil {
			item, _ = classifyAndParse(entry)
		} else if strings.Contains(e.Path, "!") {
			nested, err := extractDeclaredLibraryContent(ctx, archive)
			if err != nil || nested == nil {
				return nil, "", 0, ErrJarInvalid
			}
			item = nested.Metadata
		} else {
			return nil, "", 0, ErrJarInvalid
		}
		if !json.Valid(item.Payload) {
			item.Payload = json.RawMessage("{}")
		}
		items = append(items, ModContentItem{ID: id(i), Path: item.Path, Key: item.Key, Kind: item.Kind, Payload: item.Payload, IsDynamic: item.IsDynamic, ParseError: item.ParseError})
	}
	return items, next, total, nil
}

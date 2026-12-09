package service

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"time"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
	"mpackstation/internal/workgate"
)

type packedCatalogIcon struct {
	index  int
	digest [32]byte
}

// recordCatalogIconBlobs stores larger catalogs in stable digest-prefix
// shards. An unrelated icon changing can only replace its shard; historical
// packs and their already published extents remain individually addressable.
func (a *API) recordCatalogIconBlobs(ctx context.Context, catalog *store.Catalog) ([]string, error) {
	if len(catalog.Icons) < 256 {
		return a.recordIconBlobs(catalog)
	}
	blobs, err := a.iconBlobStore()
	if err != nil {
		return nil, err
	}
	started := time.Now()
	var warnings []string
	var shards [256][]packedCatalogIcon
	for i, icon := range catalog.Icons {
		if len(icon.Data) == 0 {
			continue
		}
		if len(icon.Data) > catalogIconMaxBytes {
			warnings = append(warnings, oversizedCatalogIconWarning(icon))
			continue
		}
		digest := sha256.Sum256(icon.Data)
		shards[digest[0]] = append(shards[digest[0]], packedCatalogIcon{index: i, digest: digest})
	}
	stored, reused, files, payloadBytes := 0, 0, 0, 0
	for _, shard := range shards {
		sort.SliceStable(shard, func(i, j int) bool {
			return bytes.Compare(shard[i].digest[:], shard[j].digest[:]) < 0
		})
		for len(shard) > 0 {
			if err := workgate.Checkpoint(ctx); err != nil {
				return nil, err
			}
			left, written, count, size, err := recordIconPackChunk(ctx, blobs, catalog.Icons, shard)
			if err != nil {
				return nil, fmt.Errorf("write icon pack: %w", err)
			}
			if written {
				stored++
			} else {
				reused++
			}
			files += count
			payloadBytes += size
			shard = left
		}
	}
	slog.Info("catalog icon pack writes completed", "written_shards", stored, "reused_shards", reused,
		"unique_icons", files, "payload_bytes", payloadBytes, "elapsed_ms", time.Since(started).Milliseconds())
	return warnings, nil
}

func recordIconPackChunk(ctx context.Context, blobs *blobstore.Store, icons []store.CatalogIcon, shard []packedCatalogIcon) ([]packedCatalogIcon, bool, int, int, error) {
	offsets := make([]int, 0, len(shard))
	payload := []byte{}
	unique := 0
	for index, entry := range shard {
		icon := &icons[entry.index]
		if index > 0 && entry.digest == shard[index-1].digest {
			prior := &icons[shard[index-1].index]
			if !bytes.Equal(prior.Data, icon.Data) {
				return nil, false, 0, 0, fmt.Errorf("distinct icons have equal SHA-256")
			}
			offsets = append(offsets, offsets[index-1])
			icon.SHA1 = prior.SHA1
			continue
		}
		if len(payload)+len(icon.Data) > blobstore.MaxIconPackBytes {
			break
		}
		offsets = append(offsets, len(payload))
		payload = append(payload, icon.Data...)
		sha := sha1.Sum(icon.Data)
		icon.SHA1 = hex.EncodeToString(sha[:])
		unique++
	}
	location, written, err := blobs.PutIconPack(ctx, payload)
	if err != nil {
		return nil, false, 0, 0, err
	}
	for i, offset := range offsets {
		icons[shard[i].index].Location = location + "/" + strconv.Itoa(offset)
	}
	return shard[len(offsets):], written, unique, len(payload), nil
}

package service

// catalog_icon_bytes.go turns one published generation's icon record into served bytes.
// The store keeps the facts (status, digest, address); this file writes the bytes into the
// content-addressed store when a generation is built and reads them back through the
// address that generation recorded, verifying the digest before anything is served.

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
)

// catalogIconMaxBytes bounds one icon's bytes. The renderer emits small fixed-size
// PNGs, so exceeding this is damage or a wrong writer, not a large icon.
const catalogIconMaxBytes = 1 << 20

// catalogIconAddressPattern is the only shape this service will hand to the blob store:
// a SHA-1 content address, which the store turns into blobs/<2>/<40> under the data
// directory. Anything else is refused rather than path-resolved.
var catalogIconAddressPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
var errCatalogIconUnavailable = errors.New("open addressed catalog icon")

// iconBlobStore opens the content-addressed store rooted at the data directory.
func (a *API) iconBlobStore() (*blobstore.Store, error) {
	if a.dataDir == "" {
		return nil, ErrUnavailable
	}
	return blobstore.New(a.dataDir)
}

// recordIconBlobs writes every rendered icon's bytes into the blob store and fills the
// address the generation will record. Icons with no bytes stay untouched: the publisher
// must not record an address for content nobody handed it.
//
// It runs before the generation is published, so the durable copy always exists ahead of
// the row that points at it. An orphaned blob is reclaimable; a row pointing at bytes that
// were never written is not.
func (a *API) recordIconBlobs(catalog *store.Catalog) ([]string, error) {
	if len(catalog.Icons) == 0 {
		return nil, nil
	}
	blobs, err := a.iconBlobStore()
	if err != nil {
		return nil, err
	}
	var warnings []string
	recorded := make(map[[32]byte]int, len(catalog.Icons))
	for index := range catalog.Icons {
		icon := &catalog.Icons[index]
		if len(icon.Data) == 0 {
			continue
		}
		if len(icon.Data) > catalogIconMaxBytes {
			warnings = append(warnings, oversizedCatalogIconWarning(*icon))
			continue
		}
		key := sha256.Sum256(icon.Data)
		if previous, ok := recorded[key]; ok && bytes.Equal(catalog.Icons[previous].Data, icon.Data) {
			icon.SHA1 = catalog.Icons[previous].SHA1
			icon.Location = catalog.Icons[previous].Location
			continue
		}
		digest, err := blobs.PutBytes(icon.Data)
		if err != nil {
			return nil, fmt.Errorf("write icon blob: %w", err)
		}
		// The store owns where it put the bytes: the address recorded here is the address
		// it resolves on a later read, not one this service guessed from the digest.
		location, err := blobs.Location(digest)
		if err != nil {
			return nil, fmt.Errorf("write icon blob: %w", err)
		}
		if !catalogIconAddressPattern.MatchString(digest) {
			return nil, fmt.Errorf("write icon blob: invalid address %q", digest)
		}
		icon.SHA1 = digest
		icon.Location = location
		recorded[key] = index
	}
	return warnings, nil
}

func oversizedCatalogIconWarning(icon store.CatalogIcon) string {
	return "图标 " + icon.ItemID + " 有 " + strconv.Itoa(len(icon.Data)) + " 字节，超过 " + strconv.Itoa(catalogIconMaxBytes) + " 字节上限，这一代不登记字节位置。"
}

// CatalogIconBytes is one key's icon content as served from the generation that
// published it. It carries no status reason: the status reads own that.
type CatalogIconBytes struct {
	Generation   string
	Completeness string
	Stale        bool
	KeyID        string
	Mime         string
	Width        int
	Height       int
	SHA256       string
	Data         []byte
}

// ReadCatalogIconBytes serves the bytes one generation addressed for one key.
//
// The four ways this can answer "no bytes" are different facts and stay separate: the
// generation never published the key, the key has no icon row, the renderer failed and
// recorded no bytes, or the row is ready but this generation recorded no address (the
// shape every generation built before bytes were addressed has). Only the last two are
// about the icon itself, and a caller that shows one message for all four is lying about
// something it did not look up.
func (a *API) ReadCatalogIconBytes(ctx context.Context, packID, generation, keyID string) (CatalogIconBytes, error) {
	defer a.beginIndexForeground()()
	var result CatalogIconBytes
	if err := a.ready(); err != nil {
		return result, err
	}
	if err := catalogDetailGeneration(generation); err != nil {
		return result, err
	}
	if m, e := a.mountedReader(ctx, packID, generation, ""); e != nil {
		return result, catalogQueryFailure(e)
	} else if m != nil {
		f, data, e := m.Icon(keyID)
		if e != nil {
			return result, catalogQueryFailure(e)
		}
		if f.Status == "" {
			return result, NotFoundError("icon_not_recorded", "这个物品没有图标")
		}
		if f.Status != "ready" {
			return result, NotFoundError("icon_failed", "图标渲染失败")
		}
		return CatalogIconBytes{Generation: m.Generation, Completeness: m.Completeness, Stale: m.Stale, KeyID: keyID, Mime: f.Mime, Width: f.Width, Height: f.Height, SHA256: f.SHA256, Data: data}, nil
	}
	file, err := a.repo.ReadCatalogIconFile(ctx, packID, generation, keyID)
	if err != nil {
		return result, catalogQueryFailure(err)
	}
	switch {
	case file.Status == "":
		return result, NotFoundError("icon_not_recorded", "这一代没有为这个 key 记录过图标")
	case file.Status != "ready":
		return result, NotFoundError("icon_failed", "这一代记录的图标渲染失败，没有字节")
	case file.Location == "":
		return result, NotFoundError("icon_bytes_unrecorded", "这一代记录了图标，但没有登记它字节的位置")
	}
	// Older file objects were inserted before blobs were addressed. INSERT OR
	// IGNORE then retained a NULL auxiliary SHA-1 even when a verified managed
	// location was recorded. Read that immutable address without changing SQL;
	// the bytes below must still pass both digests and the published length.
	if file.SHA1 == "" {
		parts := strings.Split(file.Location, "/")
		if len(parts) != 3 || parts[0] != "blobs" || !catalogIconAddressPattern.MatchString(parts[2]) || parts[1] != parts[2][:2] {
			return result, NotFoundError("icon_bytes_unrecorded", "这一代记录了图标，但没有登记它字节的位置")
		}
		file.SHA1 = parts[2]
	}
	if !catalogIconAddressPattern.MatchString(file.SHA1) {
		return result, &DomainError{Status: 409, Code: "icon_blob_corrupt", Message: "图标记录的字节地址无法解析"}
	}
	blobs, err := a.iconBlobStore()
	if err != nil {
		return result, err
	}
	body, err := readCatalogIconBlob(blobs, file)
	if errors.Is(err, errCatalogIconUnavailable) || errors.Is(err, os.ErrNotExist) {
		return result, &DomainError{Status: 409, Code: "icon_blob_unavailable", Message: "图标记录的字节已不在本机"}
	}
	if errors.Is(err, blobstore.ErrInvalidIconPack) {
		return result, &DomainError{Status: 409, Code: "icon_blob_corrupt", Message: "图标记录的字节范围无法解析"}
	}
	if err != nil {
		return result, fmt.Errorf("read icon blob: %w", err)
	}
	sum := sha256.Sum256(body)
	address := sha1.Sum(body)
	if len(body) != int(file.SizeBytes) || hex.EncodeToString(sum[:]) != file.SHA256 || hex.EncodeToString(address[:]) != file.SHA1 {
		return result, &DomainError{Status: 409, Code: "icon_blob_corrupt", Message: "图标字节与其记录的指纹不一致"}
	}
	result = CatalogIconBytes{Generation: file.Generation, Completeness: file.Completeness, Stale: file.Stale, KeyID: file.KeyID, Mime: file.Mime, Width: file.Width, Height: file.Height, SHA256: file.SHA256, Data: body}
	return result, nil
}

func readCatalogIconBlob(blobs *blobstore.Store, file store.CatalogIconFile) ([]byte, error) {
	if strings.HasPrefix(file.Location, blobstore.IconPackPrefix) {
		if file.SizeBytes > catalogIconMaxBytes {
			return nil, blobstore.ErrInvalidIconPack
		}
		return blobs.ReadIconPackExtent(file.Location, file.SizeBytes)
	}
	handle, err := blobs.Open(file.SHA1)
	if err != nil {
		return nil, errors.Join(errCatalogIconUnavailable, err)
	}
	defer handle.Close()
	return io.ReadAll(io.LimitReader(handle, int64(catalogIconMaxBytes)+1))
}

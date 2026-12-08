package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
)

func TestPackedCatalogIconExtentsAreStableAndChecked(t *testing.T) {
	a, pack := newIconBytesAPI(t)
	ctx := context.Background()
	first := []byte(iconBytesData)
	digest := sha256.Sum256(first)
	var second []byte
	for n := 0; ; n++ {
		second = []byte("different PNG " + strconv.Itoa(n))
		if sha256.Sum256(second)[0] == digest[0] {
			break
		}
	}
	catalog := iconBytesCatalog(first)
	catalog.Items[1].IconStatus = "ready"
	catalog.Icons = append(catalog.Icons, store.CatalogIcon{ItemID: "demo:planks", Mime: "image/png", Source: "generated", Data: second, Width: 32, Height: 32})
	for i := len(catalog.Icons); i < 256; i++ {
		catalog.Icons = append(catalog.Icons, store.CatalogIcon{ItemID: fmt.Sprintf("demo:duplicate_%d", i), Data: first})
	}
	if warnings, err := a.recordCatalogIconBlobs(ctx, &catalog); err != nil || len(warnings) != 0 {
		t.Fatalf("record packed icons: %v, %v", warnings, err)
	}
	firstLoc, secondLoc := catalog.Icons[0].Location, catalog.Icons[1].Location
	location := firstLoc[:strings.LastIndex(firstLoc, "/")]
	if !strings.HasPrefix(location, blobstore.IconPackPrefix) || !strings.HasPrefix(secondLoc, location+"/") || firstLoc == secondLoc || catalog.Icons[2].Location != firstLoc {
		t.Fatalf("expected two distinct extents and duplicate reuse: %s %s %s", firstLoc, secondLoc, catalog.Icons[2].Location)
	}
	reversed := store.Catalog{Icons: slices.Clone(catalog.Icons)}
	slices.Reverse(reversed.Icons)
	if _, err := a.recordCatalogIconBlobs(ctx, &reversed); err != nil {
		t.Fatal(err)
	}
	if reversed.Icons[len(reversed.Icons)-1].Location != firstLoc || reversed.Icons[len(reversed.Icons)-2].Location != secondLoc {
		t.Fatal("equivalent output changed packed locations")
	}
	catalog.Icons = catalog.Icons[:2]
	generation := publishIconGeneration(t, a, pack, "packed", catalog)
	for _, item := range catalog.Icons {
		got, err := a.ReadCatalogIconBytes(ctx, pack, generation, iconKeyID(pack, item.ItemID))
		if err != nil || !bytes.Equal(got.Data, item.Data) {
			t.Fatalf("packed icon %s: %+v, %v", item.ItemID, got, err)
		}
	}
	path := filepath.Join(a.dataDir, filepath.FromSlash(location))
	if err := os.WriteFile(path, make([]byte, len(first)+len(second)), 0600); err != nil {
		t.Fatal(err)
	}
	var domain *DomainError
	err := iconBytesError(a, pack, generation, iconKeyID(pack, "demo:door"))
	if !errors.As(err, &domain) || domain.Code != "icon_blob_corrupt" {
		t.Fatalf("corrupt extent served: %v", err)
	}
	if _, err := a.recordCatalogIconBlobs(ctx, &reversed); !errors.Is(err, blobstore.ErrInvalidIconPack) {
		t.Fatalf("corrupt pack silently reused: %v", err)
	}
}

func BenchmarkCatalogIconPersistence(b *testing.B) {
	const count = 3000
	source := make([]store.CatalogIcon, count)
	random := rand.New(rand.NewPCG(5, 27))
	for i := range source {
		data := make([]byte, 480)
		for j := range data {
			data[j] = byte(random.Uint32())
		}
		source[i] = store.CatalogIcon{ItemID: fmt.Sprintf("demo:icon_%d", i), Data: data}
	}
	for _, packed := range []bool{false, true} {
		name := "separate_files"
		if packed {
			name = "packed_extents"
		}
		b.Run(name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				a := &API{dataDir: b.TempDir()}
				catalog := store.Catalog{Icons: slices.Clone(source)}
				b.StartTimer()
				var err error
				if packed {
					_, err = a.recordCatalogIconBlobs(context.Background(), &catalog)
				} else {
					_, err = a.recordIconBlobs(&catalog)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

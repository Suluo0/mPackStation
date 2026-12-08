// Standalone architecture experiment. It does not implement the catalog API.
// Run: go run scripts/architecture/catalog-snapshot-probe.go -corpus <jsonl> -output <json>
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"
)

type term struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Immutable once constructed: query text maps to postings of compact row IDs.
// Bodies, textures, source metadata and recipe graphs are deliberately absent.
type index struct {
	rows     []term
	norms    []string
	ids      map[string]uint32
	postings map[string][]uint32
}

func grams(value string, all bool) []string {
	runes := []rune(value)
	if len(runes) == 0 {
		return nil
	}
	lengths := []int{min(3, len(runes))}
	if all {
		lengths = []int{1, 2, 3}
	}
	seen := map[string]struct{}{}
	for _, n := range lengths {
		for i := 0; i+n <= len(runes); i++ {
			seen[string(runes[i:i+n])] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for key := range seen {
		out = append(out, key)
	}
	return out
}

func build(rows []term) *index {
	i := &index{rows: rows, ids: make(map[string]uint32, len(rows)), postings: map[string][]uint32{}}
	for pos, row := range rows {
		norm := strings.ToLower(row.ID + "\x00" + row.Name)
		i.norms = append(i.norms, norm)
		i.ids[row.ID] = uint32(pos)
		for _, gram := range grams(norm, true) {
			i.postings[gram] = append(i.postings[gram], uint32(pos))
		}
	}
	return i
}

func (i *index) search(query string) []uint32 {
	query = strings.ToLower(strings.TrimSpace(query))
	keys := grams(query, false)
	if len(keys) == 0 {
		return nil
	}
	sort.Slice(keys, func(a, b int) bool { return len(i.postings[keys[a]]) < len(i.postings[keys[b]]) })
	candidates := i.postings[keys[0]]
	for _, key := range keys[1:] {
		other, next := i.postings[key], make([]uint32, 0, len(candidates))
		for a, b := 0, 0; a < len(candidates) && b < len(other); {
			switch {
			case candidates[a] == other[b]:
				next = append(next, candidates[a])
				a++
				b++
			case candidates[a] < other[b]:
				a++
			default:
				b++
			}
		}
		candidates = next
		if len(candidates) == 0 {
			break
		}
	}
	result := make([]uint32, 0, len(candidates))
	for _, row := range candidates {
		if strings.Contains(i.norms[row], query) {
			result = append(result, row)
		}
	}
	return result
}

func run() error {
	corpus := flag.String("corpus", "", "captured fixed-generation JSONL")
	output := flag.String("output", "", "JSON evidence path")
	flag.Parse()
	if *corpus == "" || *output == "" {
		return fmt.Errorf("both -corpus and -output are required")
	}
	runtime.GC()
	var before, retained runtime.MemStats
	runtime.ReadMemStats(&before)
	started := time.Now()
	f, err := os.Open(*corpus)
	if err != nil {
		return err
	}
	defer f.Close()
	var rows []term
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 65536), 1<<20)
	for scan.Scan() {
		var row term
		if err := json.Unmarshal(scan.Bytes(), &row); err != nil {
			return err
		}
		rows = append(rows, row)
	}
	if err := scan.Err(); err != nil {
		return err
	}
	load := time.Since(started)
	started = time.Now()
	idx := build(rows)
	buildTime := time.Since(started)
	runtime.GC()
	runtime.ReadMemStats(&retained)
	queries := map[string]any{}
	for _, q := range []string{"竹门", "钻石", "stone", "minecraft:bamboo_door", "门", "not-present-resource-xyz"} {
		got := idx.search(q)
		var want []uint32
		for n, norm := range idx.norms {
			if strings.Contains(norm, strings.ToLower(q)) {
				want = append(want, uint32(n))
			}
		}
		if len(got) != len(want) {
			return fmt.Errorf("search mismatch %q: %d != %d", q, len(got), len(want))
		}
		for n := range want {
			if got[n] != want[n] {
				return fmt.Errorf("search mismatch %q at row %d", q, n)
			}
		}
		// Amortize across a batch: Windows clock resolution can round a single
		// sub-millisecond operation to zero. These are batch means, not per-call
		// latency percentiles.
		times := make([]float64, 11)
		for n := range times {
			start := time.Now()
			for repeat := 0; repeat < 10000; repeat++ {
				result := idx.search(q)
				runtime.KeepAlive(result)
			}
			times[n] = float64(time.Since(start).Nanoseconds()) / 1e6 / 10000
		}
		sort.Float64s(times)
		queries[q] = map[string]any{"matches": len(got), "median_batch_mean_ms": times[5], "p95_batch_mean_ms": times[10], "batches": 11, "queries_per_batch": 10000, "verified_against_linear_scan": true}
	}
	var postings int
	for _, v := range idx.postings {
		postings += len(v)
	}
	report := map[string]any{
		"scope":      "Experimental Go in-memory substring candidate index; only IDs and resolved zh_cn names. No HTTP, pinyin, ranking, arbitrary filters, name sorting, version lifecycle, persistence, bodies, icons or recipes. Not production parity or full rebuild evidence.",
		"go_version": runtime.Version(), "rows": len(rows), "unique_grams": len(idx.postings), "posting_ids": postings,
		"corpus_load_ms": float64(load.Nanoseconds()) / 1e6, "index_build_ms": float64(buildTime.Nanoseconds()) / 1e6,
		"retained_heap_delta_bytes": int64(retained.HeapAlloc) - int64(before.HeapAlloc),
		"queries":                   queries,
	}
	runtime.KeepAlive(idx)
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*output, append(body, '\n'), 0600); err != nil {
		return err
	}
	fmt.Println(string(body))
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

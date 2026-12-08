package service

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

const (
	projectObservationCursorPrefix = "pfv1."
	projectObservationTTL          = 2 * time.Minute
	projectObservationEntryLimit   = 100_000
	projectObservationPathLimit    = 16 << 20
	projectObservationCacheLimit   = 48 << 20
)

type directoryObservation struct {
	pack, root, instance, parent string
	created                      time.Time
	size                         int
	entries                      []resourcefs.Entry
}

var projectDirectoryObservations = struct {
	sync.Mutex
	rows  map[string]directoryObservation
	bytes int
}{rows: make(map[string]directoryObservation)}
var projectObservationScanSlots = make(chan struct{}, 2)

func observeProjectDirectoryPage(ctx context.Context, b *boundProjectFiles, parent, cursor string, limit int) (resourcefs.DirectoryPage, string, error) {
	var observation directoryObservation
	var id string
	start := 0
	if strings.HasPrefix(cursor, projectObservationCursorPrefix) {
		raw := strings.TrimPrefix(cursor, projectObservationCursorPrefix)
		var suffix string
		var ok bool
		id, suffix, ok = strings.Cut(raw, ".")
		var err error
		start, err = strconv.Atoi(suffix)
		if !ok || len(id) > 100 || id == "" || err != nil || start < 0 {
			return resourcefs.DirectoryPage{}, "", projectFileInvalidArgument("目录分页位置无效")
		}
		projectDirectoryObservations.Lock()
		observation, ok = projectDirectoryObservations.rows[id]
		projectDirectoryObservations.Unlock()
		if !ok || time.Since(observation.created) >= projectObservationTTL ||
			observation.pack != b.packID || observation.root != b.rootID || observation.instance != b.instance || observation.parent != parent ||
			start >= len(observation.entries) {
			return resourcefs.DirectoryPage{}, "", &DomainError{Status: 409, Code: "project_directory_snapshot_expired", Message: "目录分页已失效，请刷新目录"}
		}
	} else {
		if cursor != "" && (strings.ContainsRune(cursor, '/') || resourcefs.ValidatePath(cursor) != nil) {
			return resourcefs.DirectoryPage{}, "", projectFileInvalidArgument("目录分页位置无效")
		}
		select {
		case projectObservationScanSlots <- struct{}{}:
		case <-ctx.Done():
			return resourcefs.DirectoryPage{}, "", ctx.Err()
		default:
			return resourcefs.DirectoryPage{}, "", &DomainError{Status: 503, Code: "project_directory_scan_busy", Message: "正在读取其它目录，请稍后刷新"}
		}
		entries, err := b.root.ObserveDirectory(ctx, parent, projectObservationEntryLimit, projectObservationPathLimit)
		<-projectObservationScanSlots
		if errors.Is(err, resourcefs.ErrDirectoryObservationChanged) {
			return resourcefs.DirectoryPage{}, "", &DomainError{Status: 409, Code: "project_directory_snapshot_expired", Message: "目录内容正在变更，请刷新目录"}
		}
		if errors.Is(err, resourcefs.ErrDirectoryObservationTooLarge) {
			return resourcefs.DirectoryPage{}, "", &DomainError{Status: 413, Code: "project_directory_too_large", Message: "这个目录的条目超出当前读取上限"}
		}
		if err != nil {
			return resourcefs.DirectoryPage{}, "", err
		}
		start = sort.Search(len(entries), func(i int) bool { return entries[i].Name > cursor })
		observation = directoryObservation{
			pack: b.packID, root: b.rootID, instance: b.instance, parent: parent, created: time.Now(), entries: entries,
		}
		if len(entries) > limit {
			id = newID("directory")
			putDirectoryObservation(id, observation)
		}
	}

	end := min(start+limit, len(observation.entries))
	page := resourcefs.DirectoryPage{Parent: parent, Total: len(observation.entries), Entries: observation.entries[start:end]}
	location := ""
	if id != "" {
		location = projectObservationCursorPrefix + id + "." + strconv.Itoa(start)
		if end < len(observation.entries) {
			page.NextCursor = projectObservationCursorPrefix + id + "." + strconv.Itoa(end)
		}
	}
	return page, location, nil
}

func putDirectoryObservation(id string, row directoryObservation) {
	cache := &projectDirectoryObservations
	row.size = 64 * cap(row.entries)
	for _, entry := range row.entries {
		row.size += len(entry.Path) + len(entry.Name)
	}
	cache.Lock()
	defer cache.Unlock()
	for key, existing := range cache.rows {
		if time.Since(existing.created) >= projectObservationTTL {
			delete(cache.rows, key)
			cache.bytes -= existing.size
		}
	}
	for len(cache.rows) > 0 && (cache.bytes+row.size > projectObservationCacheLimit || len(cache.rows) >= 64) {
		oldestKey := ""
		var oldest time.Time
		for key, existing := range cache.rows {
			if oldestKey == "" || existing.created.Before(oldest) {
				oldestKey, oldest = key, existing.created
			}
		}
		cache.bytes -= cache.rows[oldestKey].size
		delete(cache.rows, oldestKey)
	}
	cache.rows[id] = row
	cache.bytes += row.size
}

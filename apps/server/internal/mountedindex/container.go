package mountedindex

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
)

const containerMagic = "MPACK-DEMO-IDX3\n"
const segmentCommit = "COMMIT3\n"
const maxSegmentBytes = 128 << 20
const maxContainerBytes = 512 << 20
const compressedSegmentFlag uint64 = 1 << 63

var errContainerBudget = errors.New("index container exceeds resident budget")

type segmentInfo struct {
	Key           string
	Offset, Bytes int64
	Decoded       int64
	Digest        [sha256.Size]byte
	Flags         uint64
}
type segmentRecord struct {
	Key   string
	Index *Index
}
type cachedPart struct {
	Key     string
	Index   *Index
	Segment segmentInfo
}

func (s *indexContainer) Parts(prefix string) []cachedPart {
	s.mu.Lock()
	defer s.mu.Unlock()
	var parts []cachedPart
	for key, idx := range s.indexes {
		if strings.HasPrefix(key, prefix) {
			parts = append(parts, cachedPart{key, idx, s.segments[key]})
		}
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].Key < parts[j].Key })
	return parts
}

// indexContainer is the pack's one physical index file. A complete immutable
// frame is its commit unit; readers never see a partly written segment.
type indexContainer struct {
	mu                sync.Mutex
	maintenance       sync.Mutex
	path              string
	file              *os.File
	indexes           map[string]*Index
	recipeArchiveKeys map[string]string
	segments          map[string]segmentInfo
	end               int64
	revision          uint64
	decodedBytes      int64
	compressor        *zlib.Writer
	recoveredTail     int64
}

func openContainer(file string) (*indexContainer, error) {
	f, err := openIndexFile(file, false)
	if err != nil {
		return nil, err
	}
	if err := lockContainer(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("index already owned by another writer: %w", err)
	}
	if err := checkIndexFile(file, f); err != nil {
		f.Close()
		return nil, err
	}
	s := &indexContainer{file: f, path: file, indexes: map[string]*Index{}, segments: map[string]segmentInfo{}, recipeArchiveKeys: map[string]string{}}
	if err := s.recover(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *indexContainer) recover() error {
	info, err := s.file.Stat()
	if err != nil {
		return err
	}
	if info.Size() > maxContainerBytes {
		return errors.New("index container exceeds resident budget")
	}
	if info.Size() == 0 {
		if _, err := s.file.WriteAt([]byte(containerMagic), 0); err != nil {
			return err
		}
		if err := s.file.Sync(); err != nil {
			return err
		}
		s.end = int64(len(containerMagic))
		return nil
	}
	magic := make([]byte, len(containerMagic))
	if _, err := s.file.ReadAt(magic, 0); err != nil || string(magic) != containerMagic {
		return errors.New("invalid main index header")
	}
	offset := int64(len(containerMagic))
	for offset < info.Size() {
		remaining := info.Size() - offset
		if remaining < 40 {
			break
		}
		header := make([]byte, 40)
		if _, err := s.file.ReadAt(header, offset); err != nil {
			return err
		}
		size := binary.LittleEndian.Uint64(header[:8])
		n := size &^ compressedSegmentFlag
		if n == 0 || n > maxSegmentBytes {
			return errors.New("invalid index segment length")
		}
		if int64(n)+48 > remaining {
			break
		}
		payload := make([]byte, int(n))
		if _, err := s.file.ReadAt(payload, offset+40); err != nil {
			return err
		}
		marker := make([]byte, len(segmentCommit))
		if _, err := s.file.ReadAt(marker, offset+40+int64(n)); err != nil {
			return err
		}
		if string(marker) != segmentCommit {
			return errors.New("invalid index segment commit marker")
		}
		digest := sha256.Sum256(payload)
		if !bytes.Equal(digest[:], header[8:]) {
			return errors.New("index segment checksum mismatch")
		}
		if size&compressedSegmentFlag != 0 {
			payload, err = inflateSegment(payload, min(maxSegmentBytes, maxContainerBytes-s.decodedBytes))
			if err != nil {
				return err
			}
		}
		s.decodedBytes += int64(len(payload))
		if s.decodedBytes > maxContainerBytes {
			return errors.New("decoded index exceeds resident budget")
		}
		var record segmentRecord
		if err := gob.NewDecoder(bytes.NewReader(payload)).Decode(&record); err != nil {
			return err
		}
		if record.Key == "" || record.Index == nil || record.Index.Source != "" {
			return errors.New("invalid shared index segment")
		}
		if _, exists := s.indexes[record.Key]; exists {
			return errors.New("duplicate committed index segment")
		}
		if record.Index.Version == recipeRelationsVersion {
			record.Index.recipeRelationError = validateRecipeRelationPostings(record.Index)
		}
		s.indexes[record.Key] = record.Index
		s.recordRecipeArchiveKey(record.Key, record.Index)
		s.segments[record.Key] = segmentInfo{record.Key, offset, int64(n) + 48, int64(len(payload)), digest, size & compressedSegmentFlag}
		offset += int64(n) + 48
	}
	s.end = offset
	if offset != info.Size() {
		s.recoveredTail = info.Size() - offset
		if err := s.file.Truncate(offset); err != nil {
			return err
		}
		return s.file.Sync()
	}
	return nil
}

func (s *indexContainer) recordRecipeArchiveKey(key string, index *Index) {
	if index.Version == recipeRelationsVersion && index.RecipeArchiveSHA1 != "" {
		s.recipeArchiveKeys[index.RecipeArchiveSHA1] = key
	}
}

func (s *indexContainer) lookupRecipeArchive(sha1 string) (string, *Index, segmentInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.recipeArchiveKeys[sha1]
	return key, s.indexes[key], s.segments[key]
}

func (s *indexContainer) Lookup(key string) (*Index, segmentInfo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, ok := s.indexes[key]
	return idx, s.segments[key], ok
}
func (s *indexContainer) Append(key string, idx *Index) (segmentInfo, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return segmentInfo{}, false, os.ErrClosed
	}
	if prior, ok := s.segments[key]; ok {
		return prior, false, nil
	}
	if idx == nil || idx.Source != "" {
		return segmentInfo{}, false, errors.New("source bindings must not be stored in shared segments")
	}
	var buffer bytes.Buffer
	if err := gob.NewEncoder(&buffer).Encode(segmentRecord{key, idx}); err != nil {
		return segmentInfo{}, false, err
	}
	if buffer.Len() == 0 || buffer.Len() > maxSegmentBytes {
		return segmentInfo{}, false, errors.New("index segment exceeds budget")
	}
	decodedSize := int64(buffer.Len())
	if s.decodedBytes+decodedSize > maxContainerBytes {
		return segmentInfo{}, false, errContainerBudget
	}
	payload, flag, err := compressSegment(buffer.Bytes(), &s.compressor)
	if err != nil {
		return segmentInfo{}, false, err
	}
	if s.end+int64(len(payload))+48 > maxContainerBytes {
		return segmentInfo{}, false, errContainerBudget
	}
	header := make([]byte, 40)
	binary.LittleEndian.PutUint64(header[:8], uint64(len(payload))|flag)
	digest := sha256.Sum256(payload)
	copy(header[8:], digest[:])
	at := s.end
	rollback := func(err error) (segmentInfo, bool, error) {
		if truncateErr := s.file.Truncate(at); truncateErr != nil {
			return segmentInfo{}, false, errors.Join(err, truncateErr)
		}
		return segmentInfo{}, false, err
	}
	if _, err := s.file.Seek(at, io.SeekStart); err != nil {
		return segmentInfo{}, false, err
	}
	for _, part := range [][]byte{header, payload, []byte(segmentCommit)} {
		if _, err := s.file.Write(part); err != nil {
			return rollback(err)
		}
	}
	if err := s.file.Sync(); err != nil {
		return rollback(err)
	}
	info := segmentInfo{key, at, int64(len(payload) + 48), decodedSize, digest, flag}
	s.revision++
	s.end += info.Bytes
	s.decodedBytes += decodedSize
	s.indexes[key] = idx
	s.recordRecipeArchiveKey(key, idx)
	s.segments[key] = info
	return info, true, nil
}
func (s *indexContainer) Stats() (int, int64, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.segments), s.end, s.recoveredTail
}
func (s *indexContainer) Close() error {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	return err
}

// Compression is signalled per frame. A warm v3 index remains readable and
// new segments can append without rewriting or revalidating the legacy frames.
func compressSegment(payload []byte, cached **zlib.Writer) ([]byte, uint64, error) {
	var out bytes.Buffer
	writer := *cached
	if writer == nil {
		var err error
		writer, err = zlib.NewWriterLevel(&out, zlib.BestSpeed)
		if err != nil {
			return nil, 0, err
		}
		*cached = writer
	} else {
		writer.Reset(&out)
	}
	// The writer otherwise retains the last frame's output buffer.
	defer writer.Reset(io.Discard)
	if _, writeErr := writer.Write(payload); writeErr != nil {
		return nil, 0, errors.Join(writeErr, writer.Close())
	}
	if err := writer.Close(); err != nil {
		return nil, 0, err
	}
	if out.Len() >= len(payload) {
		return payload, 0, nil
	}
	return out.Bytes(), compressedSegmentFlag, nil
}

func inflateSegment(payload []byte, limit int64) ([]byte, error) {
	reader, err := zlib.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	_, err = io.Copy(&out, io.LimitReader(reader, limit+1))
	if err = errors.Join(err, reader.Close()); err != nil {
		return nil, err
	}
	if int64(out.Len()) > limit {
		return nil, errors.New("decoded index segment exceeds budget")
	}
	return out.Bytes(), nil
}

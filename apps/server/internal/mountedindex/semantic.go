package mountedindex

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"crypto/sha256"
	"encoding/gob"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"
)

// SemanticCache is shared by all packs in one installation. A corrupt or
// evicted frame is a miss. There are no host IDs or paths in its payload.
type SemanticCache struct{ Dir string }

const maxFrame = 128 << 20

var writers sync.Pool
var frameName = regexp.MustCompile("^[0-9a-f]{64}[.](seg|png)$")

func (c SemanticCache) Load(key string, dst any) bool {
	name := fmt.Sprintf("%x.seg", sha256.Sum256([]byte(key)))
	f, err := os.Open(filepath.Join(c.Dir, name))
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 33 || st.Size() > maxFrame {
		return false
	}
	data := make([]byte, st.Size())
	if _, err = io.ReadFull(f, data); err != nil {
		return false
	}
	sum := sha256.New()
	sum.Write([]byte(key))
	sum.Write(data[32:])
	if !bytes.Equal(sum.Sum(nil), data[:32]) {
		return false
	}
	raw := bytes.NewReader(data[33:])
	switch data[32] {
	case 0:
		return gob.NewDecoder(raw).Decode(dst) == nil
	case 1:
		// Stream into gob's own message buffer. A second growing copy of
		// the full uncompressed segment is costly during parallel reopen.
		z, err := zlib.NewReader(raw)
		if err != nil {
			return false
		}
		limited := &io.LimitedReader{R: z, N: maxFrame + 1}
		err = gob.NewDecoder(limited).Decode(dst)
		if err == nil {
			// Consume the checksum and reject oversized decoded frames.
			_, err = io.Copy(io.Discard, limited)
		}
		return z.Close() == nil && err == nil && limited.N > 0
	default:
		return false
	}
}

func (c SemanticCache) Save(key string, value any) error {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(value); err != nil {
		return err
	}
	if buf.Len() > maxFrame-33 {
		return errors.New("semantic segment exceeds frame budget")
	}
	w, _ := writers.Get().(*zlib.Writer)
	body, flag, err := compressSegment(buf.Bytes(), &w)
	if err != nil {
		return err
	}
	writers.Put(w)
	var frame [33]byte
	if flag != 0 {
		frame[32] = 1
	}
	sum := sha256.New()
	sum.Write([]byte(key))
	sum.Write(frame[32:])
	sum.Write(body)
	copy(frame[:], sum.Sum(nil))
	return c.put(fmt.Sprintf("%x.seg", sha256.Sum256([]byte(key))), frame[:], body)
}

func (c SemanticCache) put(name string, parts ...[]byte) error {
	if err := os.MkdirAll(c.Dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(c.Dir, ".writing-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	for _, p := range parts {
		if _, err = tmp.Write(p); err != nil {
			tmp.Close()
			return err
		}
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(c.Dir, name))
}

func (c SemanticCache) PutIcon(data []byte) (string, error) {
	name := fmt.Sprintf("%x.png", sha256.Sum256(data))
	if _, err := os.Stat(filepath.Join(c.Dir, name)); err == nil {
		if _, ok := c.Icon(name); ok {
			return name, nil
		}
	}
	return name, c.put(name, data)
}
func (c SemanticCache) Icon(name string) ([]byte, bool) {
	if !frameName.MatchString(name) || filepath.Ext(name) != ".png" {
		return nil, false
	}
	f, err := os.Open(filepath.Join(c.Dir, name))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, 1<<20))
	return body, err == nil && fmt.Sprintf("%x.png", sha256.Sum256(body)) == name
}

// Trim affects only regenerable frames. A concurrent reader owns an open
// handle or a decoded value, and tolerates a miss on the next request.
func (c SemanticCache) Trim(budget int64, maxAge time.Duration) error {
	files, err := os.ReadDir(c.Dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var entries []os.FileInfo
	var total int64
	for _, file := range files {
		if !frameName.MatchString(file.Name()) || !file.Type().IsRegular() {
			continue
		}
		if info, e := file.Info(); e == nil {
			entries = append(entries, info)
			total += info.Size()
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ModTime().Before(entries[j].ModTime()) })
	for _, info := range entries {
		if total <= budget && time.Since(info.ModTime()) <= maxAge {
			break
		}
		p := filepath.Join(c.Dir, info.Name())
		if now, e := os.Lstat(p); e == nil && os.SameFile(now, info) {
			if e = os.Remove(p); e != nil && !os.IsNotExist(e) {
				return e
			}
			total -= info.Size()
		}
	}
	return nil
}

// Locator references the compressed data range, not a copy of the entry.
// The caller verifies the enclosing archive identity before use.
type Locator struct {
	Offset                int64
	Compressed, Size, CRC uint32
	Method                uint16
}

func (l Locator) Read(file io.ReaderAt, maxBytes uint32) ([]byte, error) {
	if l.Offset < 0 || l.Size > maxBytes || l.Compressed > 256<<20 {
		return nil, ErrArchiveChanged
	}
	var r io.Reader = io.NewSectionReader(file, l.Offset, int64(l.Compressed))
	switch l.Method {
	case 8:
		z := flate.NewReader(r)
		defer z.Close()
		r = z
	case 0:
	default:
		return nil, ErrArchiveChanged
	}
	body, err := io.ReadAll(io.LimitReader(r, int64(l.Size)+1))
	if err != nil || len(body) != int(l.Size) || crc32.ChecksumIEEE(body) != l.CRC {
		return nil, ErrArchiveChanged
	}
	return body, nil
}

func (c SemanticCache) Exists(key string) bool {
	st, err := os.Stat(filepath.Join(c.Dir, fmt.Sprintf("%x.seg", sha256.Sum256([]byte(key)))))
	return err == nil && st.Mode().IsRegular()
}

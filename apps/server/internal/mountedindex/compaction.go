package mountedindex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"

	"mpackstation/internal/workgate"
)

// Keep short edit/undo bursts append-only. A full container always gets one
// opportunity to reclaim stale segments, irrespective of these thresholds.
const (
	staleFrameThreshold = 16
	staleBytesThreshold = 16 << 20
)

func (w *workspace) appendSegment(ctx context.Context, session *archiveSession, key string, idx *Index) (segmentInfo, bool, error) {
	info, built, err := w.store.Append(key, idx)
	if !errors.Is(err, errContainerBudget) {
		return info, built, err
	}
	if compactErr := w.reclaim(ctx, session); compactErr != nil {
		return info, false, errors.Join(err, compactErr)
	}
	return w.store.Append(key, idx)
}

// Normal sweeps run on the idle worker, even if the last source was a hit.
// A foreground operation can interrupt the copy without waiting on its lock.
func (w *workspace) reclaim(ctx context.Context, pending *archiveSession) error {
	w.mu.Lock()
	s := w.store
	w.mu.Unlock()
	if s == nil {
		return nil
	}
	force := pending != nil
	s.mu.Lock()
	revision := s.revision
	small := len(s.indexes) < staleFrameThreshold && s.decodedBytes < staleBytesThreshold
	s.mu.Unlock()
	if small && !force {
		return nil
	}
	live, err := w.liveArchives(ctx, pending, force)
	if err != nil || live == nil {
		return err
	}
	return workgate.RetryWhenIdle(ctx, func(op context.Context) error {
		_, err := s.compact(op, live, revision, force)
		return err
	})
}

// liveArchives requires a verified digest for every selected input. Never
// discard an unopened source just because only recipe search was requested.
// Only a hard capacity failure justifies opening additional archives.
func (w *workspace) liveArchives(ctx context.Context, session *archiveSession, force bool) (map[string]bool, error) {
	live := make(map[string]bool, len(w.inputs))
	if session != nil {
		live[session.sha] = true
	}
	var unknown []Input
	w.mu.Lock()
	for source, in := range w.inputs {
		found := session != nil && source == session.input.ModID
		add := func(b sourceBinding) {
			if b.Index != nil {
				live[b.Index.SHA256] = true
				found = true
			}
		}
		add(w.ready[source])
		add(w.relationReady[source])
		for _, b := range w.partial[source] {
			add(b)
		}
		if !found {
			unknown = append(unknown, in)
		}
	}
	w.mu.Unlock()
	if len(unknown) > 0 && !force {
		return nil, nil
	}
	// A gated cold open must never occupy the foreground pool. A user read
	// joining that future would otherwise be waiting for itself to finish.
	scan := archivePool{openFile: w.pool.openFile}
	defer scan.close()
	for _, in := range unknown {
		if err := workgate.Checkpoint(ctx); err != nil {
			return nil, err
		}
		s, release, err := scan.acquire(ctx, in)
		if err != nil {
			return nil, err
		}
		live[s.sha] = true
		release()
	}
	return live, nil
}

// checkIndexFile prevents a writer that opened the old file immediately
// before a swap from appending to the now unlinked container.
func checkIndexFile(path string, f *os.File) error {
	a, err := f.Stat()
	if err != nil {
		return err
	}
	b, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !b.Mode().IsRegular() || !os.SameFile(a, b) {
		return errors.New("index path changed")
	}
	return nil
}

// compact copies immutable frames verbatim, including any separately indexed
// files needed by a whole-source frame. Readers and appends may continue during
// the copy. An intervening append vetoes publication of this snapshot.
func (s *indexContainer) compact(ctx context.Context, live map[string]bool, revision uint64, force bool) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	s.mu.Lock()
	old, end := s.file, s.end
	if old == nil {
		s.mu.Unlock()
		return 0, os.ErrClosed
	}
	if s.revision != revision {
		s.mu.Unlock()
		return 0, nil
	}
	keep := make(map[string]*Index)
	var keys []string
	for k, idx := range s.indexes {
		if live[idx.SHA256] {
			keys = append(keys, k)
		}
	}
	var frames []segmentInfo
	var decoded int64
	for len(keys) > 0 {
		k := keys[len(keys)-1]
		keys = keys[:len(keys)-1]
		if keep[k] != nil {
			continue
		}
		idx := s.indexes[k]
		if idx == nil {
			s.mu.Unlock()
			return 0, errors.New("missing index dependency")
		}
		keep[k] = idx
		frame := s.segments[k]
		frames = append(frames, frame)
		decoded += frame.Decoded
		keys = append(keys, idx.Dependencies...)
	}
	dropped := len(s.indexes) - len(keep)
	reclaim := s.decodedBytes - decoded
	s.mu.Unlock()
	if dropped == 0 || !force && dropped < staleFrameThreshold && reclaim < staleBytesThreshold {
		return 0, nil
	}
	sort.Slice(frames, func(i, j int) bool { return frames[i].Offset < frames[j].Offset })
	root, err := os.OpenRoot(filepath.Dir(s.path))
	if err != nil {
		return 0, err
	}
	defer root.Close()
	base := filepath.Base(s.path)
	stage := base + ".compacting"
	// The locked main file is always authoritative on reopen, even after
	// interruption between syncing the stage and publishing it.
	if err := discardInterruptedStage(root, stage); err != nil {
		return 0, err
	}
	dst, err := openIndexFile(s.path+".compacting", true)
	if err != nil {
		return 0, err
	}
	defer func() {
		if dst != nil {
			dst.Close()
			_ = root.Remove(stage)
		}
	}()
	if err = lockContainer(dst); err != nil {
		return 0, err
	}
	if _, err = io.WriteString(dst, containerMagic); err != nil {
		return 0, err
	}
	offset := int64(len(containerMagic))
	segments := make(map[string]segmentInfo, len(frames))
	buf := make([]byte, 128<<10)
	for _, frame := range frames {
		if err := workgate.Checkpoint(ctx); err != nil {
			return 0, err
		}
		if err = copyFrame(ctx, dst, old, frame, buf); err != nil {
			return 0, err
		}
		frame.Offset = offset
		segments[frame.Key] = frame
		offset += frame.Bytes
	}
	if err = dst.Sync(); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if s.end != end || s.file != old {
		return 0, errors.New("index changed during compaction")
	}
	if err = checkIndexFile(s.path, old); err != nil {
		return 0, err
	}
	if err = checkIndexFile(s.path+".compacting", dst); err != nil {
		return 0, err
	}
	if err = root.Rename(stage, base); err != nil {
		return 0, err
	}
	s.file, dst = dst, nil
	s.revision++
	s.indexes, s.segments, s.end, s.decodedBytes = keep, segments, offset, decoded
	s.recipeArchiveKeys = make(map[string]string)
	for _, frame := range frames {
		s.recordRecipeArchiveKey(frame.Key, keep[frame.Key])
	}
	return dropped, old.Close()
}

func discardInterruptedStage(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("unexpected compaction stage")
	}
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	var magic [len(containerMagic)]byte
	_, err = io.ReadFull(f, magic[:])
	if err = errors.Join(err, f.Close()); err != nil || string(magic[:]) != containerMagic {
		return errors.New("unrecognized compaction stage")
	}
	return root.Remove(name)
}

func copyFrame(ctx context.Context, dst io.Writer, src io.ReaderAt, frame segmentInfo, buf []byte) error {
	var header [40]byte
	if _, err := src.ReadAt(header[:], frame.Offset); err != nil {
		return err
	}
	size := uint64(frame.Bytes - 48)
	if binary.LittleEndian.Uint64(header[:8]) != size|frame.Flags || !bytes.Equal(header[8:], frame.Digest[:]) {
		return errors.New("index frame changed")
	}
	if _, err := dst.Write(header[:]); err != nil {
		return err
	}
	h := sha256.New()
	reader := archiveContextReader{ctx, io.NewSectionReader(src, frame.Offset+40, int64(size))}
	n, err := io.CopyBuffer(io.MultiWriter(dst, h), reader, buf)
	if err != nil {
		return err
	}
	if n != int64(size) || !bytes.Equal(h.Sum(nil), frame.Digest[:]) {
		return errors.New("index frame checksum mismatch")
	}
	var commit [len(segmentCommit)]byte
	if _, err = src.ReadAt(commit[:], frame.Offset+frame.Bytes-int64(len(commit))); err != nil {
		return err
	}
	if string(commit[:]) != segmentCommit {
		return errors.New("index frame missing commit")
	}
	_, err = dst.Write(commit[:])
	return err
}

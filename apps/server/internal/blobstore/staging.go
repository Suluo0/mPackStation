package blobstore

import (
	"context"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // import manifest identity algorithm
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

var (
	ErrStageBudget   = errors.New("blob staging budget exhausted")
	ErrStageTooLarge = errors.New("staged object exceeds reserved size")
	ErrStageState    = errors.New("invalid staged object state")
)

// BudgetLimits tracks distinct resources. ScratchBytes includes source staging
// and the worst-case target-root copy required for cross-volume publication.
type BudgetLimits struct {
	ScratchBytes   int64
	BufferBytes    int64
	StageSlots     int
	ReaderSlots    int
	FileHandles    int
	Operations     int
	BufferPerStage int64
}

// DefaultImportBudget is sized for the import worker pool. It is a blob staging
// budget, not a claim about all process memory or disk usage.
func DefaultImportBudget() BudgetLimits {
	return BudgetLimits{ScratchBytes: 2 << 30, BufferBytes: 1 << 20, StageSlots: 6, ReaderSlots: 6, FileHandles: 16, Operations: 8, BufferPerStage: 64 << 10}
}

type BudgetSnapshot struct {
	ScratchBytes int64
	BufferBytes  int64
	StageSlots   int
	ReaderSlots  int
	FileHandles  int
	Operations   int
}

type Stager struct {
	root, temp string
	mu         sync.Mutex
	recoveryMu sync.RWMutex
	recovered  bool
	changed    chan struct{}
	limits     BudgetLimits
	used       BudgetSnapshot
	pending    map[*Stage]struct{}
}

var stagerRegistry = struct {
	sync.Mutex
	byRoot map[string]*Stager
}{byRoot: make(map[string]*Stager)}

// NewStager returns the process-shared staging owner for one data root. The
// Repeated construction for the same root reuses the same in-process budget
// and cleanup owner. Recovery of ownerless files is a separate explicit step.
func NewStager(root string, limits BudgetLimits) (*Stager, error) {
	if root == "" {
		return nil, errors.New("staging root is empty")
	}
	if limits.ScratchBytes <= 0 || limits.BufferBytes <= 0 || limits.StageSlots <= 0 || limits.ReaderSlots <= 0 || limits.FileHandles <= 0 || limits.Operations <= 0 || limits.BufferPerStage <= 0 {
		return nil, errors.New("staging budget limits must be positive")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve staging root: %w", err)
	}
	root = filepath.Clean(root)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("create staging root: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("canonicalize staging root: %w", err)
	}
	root = filepath.Clean(resolved)
	rootKey := root
	if runtime.GOOS == "windows" {
		rootKey = strings.ToLower(rootKey)
	}
	stagerRegistry.Lock()
	defer stagerRegistry.Unlock()
	if existing := stagerRegistry.byRoot[rootKey]; existing != nil {
		if existing.limits != limits {
			return nil, errors.New("staging root already has a different active budget")
		}
		return existing, nil
	}
	temp := filepath.Join(root, "tmp")
	if err := os.MkdirAll(temp, 0o755); err != nil {
		return nil, fmt.Errorf("create staging directory: %w", err)
	}
	stager := &Stager{root: root, temp: temp, limits: limits, changed: make(chan struct{}), pending: make(map[*Stage]struct{})}
	stagerRegistry.byRoot[rootKey] = stager
	return stager, nil
}

// RecoverOrphanStages removes only this package's versioned source-stage files.
// It must be called by process composition after acquiring the application's
// single-instance lock and before task handlers can start. NewStager itself
// never deletes files. The explicit call refuses to run while this owner has
// operations, stages, readers, handles, or retryable cleanup leases.
func (s *Stager) RecoverOrphanStages(ctx context.Context) error {
	if s == nil {
		return errors.New("nil staging owner")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.recoveryMu.Lock()
	defer s.recoveryMu.Unlock()
	if s.recovered {
		return nil
	}
	s.mu.Lock()
	active := s.used != (BudgetSnapshot{}) || len(s.pending) != 0
	s.mu.Unlock()
	if active {
		return errors.New("cannot recover staged files while staging resources are active")
	}
	entries, err := os.ReadDir(s.temp)
	if err != nil {
		return fmt.Errorf("scan staging directory: %w", err)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "mpack-stage-v1-") {
			continue
		}
		if err := os.Remove(filepath.Join(s.temp, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove stale stage %q: %w", entry.Name(), err)
		}
	}
	s.recovered = true
	return nil
}

func (s *Stager) Snapshot() BudgetSnapshot {
	if s == nil {
		return BudgetSnapshot{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.used
}

func (s *Stager) Begin(ctx context.Context, operationID string) (*Operation, error) {
	if s == nil || operationID == "" || len(operationID) > 128 || strings.ContainsAny(operationID, "\r\n\x00") {
		return nil, errors.New("invalid staging operation identity")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.retryPending(ctx); err != nil {
		return nil, fmt.Errorf("recover staged cleanup before new operation: %w", err)
	}
	s.recoveryMu.RLock()
	defer s.recoveryMu.RUnlock()
	for {
		s.mu.Lock()
		if err := ctx.Err(); err != nil {
			s.mu.Unlock()
			return nil, err
		}
		if s.used.Operations < s.limits.Operations {
			s.used.Operations++
			s.signalLocked()
			s.mu.Unlock()
			return &Operation{stager: s, id: operationID}, nil
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		}
	}
}

func (s *Stager) acquireFile(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.used.FileHandles >= s.limits.FileHandles {
		return ErrStageBudget
	}
	s.used.FileHandles++
	s.signalLocked()
	return nil
}

func (s *Stager) releaseFile() {
	s.mu.Lock()
	s.used.FileHandles--
	s.signalLocked()
	s.mu.Unlock()
}

func (s *Stager) acquireReader(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for {
		s.mu.Lock()
		if s.used.ReaderSlots < s.limits.ReaderSlots {
			s.used.ReaderSlots++
			s.signalLocked()
			s.mu.Unlock()
			if err := ctx.Err(); err != nil {
				s.releaseReader()
				return err
			}
			return nil
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

func (s *Stager) releaseReader() {
	s.mu.Lock()
	s.used.ReaderSlots--
	s.signalLocked()
	s.mu.Unlock()
}

func (s *Stager) signalLocked() { close(s.changed); s.changed = make(chan struct{}) }

type Operation struct {
	stager *Stager
	id     string
	mu     sync.Mutex
	closed bool
	stages int
	roots  int
}

func (o *Operation) ID() string {
	if o == nil {
		return ""
	}
	return o.id
}

// OpenFileRoot binds an import operation to a verified OS directory handle.
// Targets derived from it are root-relative and cannot re-interpret ancestors.
func (o *Operation) OpenFileRoot(ctx context.Context, path string) (*FileRoot, error) {
	if o == nil || o.stager == nil || path == "" {
		return nil, errors.New("invalid file root")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o.mu.Lock()
	closed := o.closed
	o.mu.Unlock()
	if closed {
		return nil, ErrStageState
	}
	if err := o.stager.acquireFile(ctx); err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(path)
	if err != nil {
		o.stager.releaseFile()
		return nil, err
	}
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		_ = r.Close()
		o.stager.releaseFile()
		return nil, ErrStageState
	}
	o.roots++
	o.mu.Unlock()
	return &FileRoot{root: r, op: o}, nil
}

func (o *Operation) Close() error {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		return nil
	}
	if o.stages != 0 || o.roots != 0 {
		o.mu.Unlock()
		return ErrStageState
	}
	o.closed = true
	o.mu.Unlock()
	o.stager.mu.Lock()
	o.stager.used.Operations--
	o.stager.signalLocked()
	o.stager.mu.Unlock()
	return nil
}

type StageRequest struct{ MaxBytes int64 }

type ExpectedDigests struct {
	SHA1, SHA256, SHA512 string
	Size                 int64 // negative means unknown
}

type VerifiedReceipt struct {
	SHA1, SHA256, SHA512 string
	Size                 int64
}

type stageState uint8

const (
	stageOpen stageState = iota
	stageSealed
	stageCommitting
	stageDiscarding
	stageCleanupPending
	stageCommitted
	stageDiscarded
)

// Stage is a single-owner writer. A sealed reader lease retains its quota until
// Close. Commit and discard stop new opens and drain readers before releasing it.
type Stage struct {
	op                                             *Operation
	file                                           *os.File
	path                                           string
	max                                            int64
	reservedScratch, reservedBuffer                int64
	reservedFD, reservedCommitFD, reservedVerifyFD bool
	mu                                             sync.Mutex
	state                                          stageState
	written                                        int64
	readers                                        int
	changed                                        chan struct{}
	receipt                                        VerifiedReceipt
	pendingTarget                                  *FileTarget
	pendingTemp                                    string
	pendingRelease                                 func()
}

func (o *Operation) Reserve(ctx context.Context, req StageRequest) (*Stage, error) {
	if o == nil || o.stager == nil || req.MaxBytes <= 0 {
		return nil, errors.New("invalid stage request")
	}
	o.mu.Lock()
	closed := o.closed
	o.mu.Unlock()
	if closed {
		return nil, ErrStageState
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := o.stager
	// Reserve a second max-sized slot for a target-root temp copy when the target
	// is on another volume. The budget remains held until that copy is published.
	scratch := req.MaxBytes * 2
	if scratch < req.MaxBytes {
		return nil, ErrStageTooLarge
	}
	buffer := s.limits.BufferPerStage
	if scratch > s.limits.ScratchBytes || buffer > s.limits.BufferBytes {
		return nil, ErrStageBudget
	}
	for {
		s.mu.Lock()
		if err := ctx.Err(); err != nil {
			s.mu.Unlock()
			return nil, err
		}
		if s.used.StageSlots < s.limits.StageSlots && s.used.ScratchBytes+scratch <= s.limits.ScratchBytes && s.used.BufferBytes+buffer <= s.limits.BufferBytes {
			s.used.StageSlots++
			s.used.ScratchBytes += scratch
			s.used.BufferBytes += buffer
			s.signalLocked()
			s.mu.Unlock()
			break
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		}
	}
	if err := s.acquireFile(ctx); err != nil {
		s.release(scratch, buffer)
		return nil, err
	}
	if err := s.acquireFile(ctx); err != nil {
		s.releaseFile()
		s.release(scratch, buffer)
		return nil, err
	}
	if err := s.acquireFile(ctx); err != nil {
		s.releaseFile()
		s.releaseFile()
		s.release(scratch, buffer)
		return nil, err
	}
	f, err := os.CreateTemp(s.temp, "mpack-stage-v1-")
	if err != nil {
		s.releaseFile()
		s.releaseFile()
		s.releaseFile()
		s.release(scratch, buffer)
		return nil, err
	}
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		_ = f.Close()
		_ = os.Remove(f.Name())
		s.releaseFile()
		s.releaseFile()
		s.releaseFile()
		s.release(scratch, buffer)
		return nil, ErrStageState
	}
	o.stages++
	o.mu.Unlock()
	return &Stage{op: o, file: f, path: f.Name(), max: req.MaxBytes, reservedScratch: scratch, reservedBuffer: buffer,
		reservedFD: true, reservedCommitFD: true, reservedVerifyFD: true, changed: make(chan struct{})}, nil
}

func (s *Stage) Write(p []byte) (int, error) {
	if s == nil {
		return 0, ErrStageState
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != stageOpen || s.file == nil {
		return 0, ErrStageState
	}
	if int64(len(p)) > s.max-s.written {
		return 0, ErrStageTooLarge
	}
	n, err := s.file.Write(p)
	s.written += int64(n)
	return n, err
}

// Seal measures the staged file independently. Provider digests/size are only
// cross-check expectations and never become the verified receipt themselves.
func (s *Stage) Seal(ctx context.Context, expected ExpectedDigests) (VerifiedReceipt, error) {
	if s == nil {
		return VerifiedReceipt{}, ErrStageState
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != stageOpen || s.file == nil {
		return VerifiedReceipt{}, ErrStageState
	}
	if err := ctx.Err(); err != nil {
		return VerifiedReceipt{}, err
	}
	if err := s.file.Sync(); err != nil {
		return VerifiedReceipt{}, err
	}
	h1, h256, h512 := sha1.New(), sha256.New(), sha512.New()
	n, copyErr := io.Copy(io.MultiWriter(h1, h256, h512), contextReader{ctx: ctx, r: io.NewSectionReader(s.file, 0, s.written)})
	if copyErr != nil {
		return VerifiedReceipt{}, copyErr
	}
	receipt := VerifiedReceipt{SHA1: hex.EncodeToString(h1.Sum(nil)), SHA256: hex.EncodeToString(h256.Sum(nil)), SHA512: hex.EncodeToString(h512.Sum(nil)), Size: n}
	if n != s.written || n > s.max {
		return VerifiedReceipt{}, errors.New("staged object size changed during seal")
	}
	if expected.Size >= 0 && expected.Size != n {
		return VerifiedReceipt{}, errors.New("staged object size does not match provider receipt")
	}
	for _, pair := range [][2]string{{expected.SHA1, receipt.SHA1}, {expected.SHA256, receipt.SHA256}, {expected.SHA512, receipt.SHA512}} {
		if pair[0] != "" && !strings.EqualFold(pair[0], pair[1]) {
			return VerifiedReceipt{}, errors.New("staged object digest does not match provider receipt")
		}
	}
	s.receipt, s.state = receipt, stageSealed
	return receipt, nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// VerifiedReader gives archive consumers ReaderAt/Seeker without copying the
// entire object into memory. Its receipt is immutable and tied to this lease.
type VerifiedReader interface {
	io.Reader
	io.ReaderAt
	io.Seeker
	io.Closer
	Receipt() VerifiedReceipt
}

type stageReader struct {
	stage  *Stage
	mu     sync.Mutex
	offset int64
	closed bool
	once   sync.Once
}

func (r *stageReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, os.ErrClosed
	}
	n, err := r.stage.file.ReadAt(p, r.offset)
	r.offset += int64(n)
	return n, err
}
func (r *stageReader) ReadAt(p []byte, off int64) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, os.ErrClosed
	}
	return r.stage.file.ReadAt(p, off)
}
func (r *stageReader) Seek(off int64, whence int) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, os.ErrClosed
	}
	base := int64(0)
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		base = r.offset
	case io.SeekEnd:
		base = r.stage.receipt.Size
	default:
		return 0, errors.New("invalid seek whence")
	}
	if off < -base {
		return 0, errors.New("negative seek position")
	}
	r.offset = base + off
	return r.offset, nil
}
func (r *stageReader) Receipt() VerifiedReceipt { return r.stage.receipt }
func (r *stageReader) Close() error {
	r.once.Do(func() {
		r.mu.Lock()
		r.closed = true
		r.mu.Unlock()
		s := r.stage
		s.mu.Lock()
		s.readers--
		close(s.changed)
		s.changed = make(chan struct{})
		s.mu.Unlock()
		s.op.stager.mu.Lock()
		s.op.stager.used.ReaderSlots--
		s.op.stager.signalLocked()
		s.op.stager.mu.Unlock()
	})
	return nil
}

func (s *Stage) Open(ctx context.Context) (VerifiedReader, error) {
	if s == nil {
		return nil, ErrStageState
	}
	stager := s.op.stager
	if err := stager.acquireReader(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != stageSealed {
		stager.releaseReader()
		return nil, ErrStageState
	}
	s.readers++
	return &stageReader{stage: s}, nil
}

// FileTarget binds publication to a directory handle and validated relative
// path. Its root is never re-opened by path after construction.
type FileRoot struct {
	root   *os.Root
	op     *Operation
	mu     sync.Mutex
	closed bool
	uses   int
}
type FileTarget struct {
	fileRoot     *FileRoot
	relativePath string
}

func (r *FileRoot) Target(relativePath string) (FileTarget, error) {
	clean := filepath.Clean(filepath.FromSlash(relativePath))
	if r == nil || relativePath == "" || filepath.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) || strings.Contains(clean, ":") {
		return FileTarget{}, errors.New("invalid file commit target")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return FileTarget{}, ErrStageState
	}
	return FileTarget{fileRoot: r, relativePath: clean}, nil
}

func (r *FileRoot) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	if r.uses != 0 {
		r.mu.Unlock()
		return ErrStageState
	}
	r.closed = true
	r.mu.Unlock()
	err := r.root.Close()
	r.op.mu.Lock()
	r.op.roots--
	r.op.mu.Unlock()
	r.op.stager.releaseFile()
	return err
}

func (t FileTarget) acquire() (*os.Root, func(), error) {
	if t.fileRoot == nil {
		return nil, nil, ErrStageState
	}
	r := t.fileRoot
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, nil, ErrStageState
	}
	r.uses++
	return r.root, func() { r.mu.Lock(); r.uses--; r.mu.Unlock() }, nil
}

func (s *Stage) CommitFile(ctx context.Context, target FileTarget) error {
	if s == nil || target.fileRoot == nil {
		return ErrStageState
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.state != stageSealed {
		s.mu.Unlock()
		return ErrStageState
	}
	s.state = stageCommitting
	for s.readers > 0 {
		ch := s.changed
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.state = stageSealed
			s.mu.Unlock()
			return ctx.Err()
		case <-ch:
		}
		s.mu.Lock()
	}
	s.mu.Unlock()
	root, releaseRoot, err := target.acquire()
	if err != nil {
		return s.restoreSealed(err)
	}
	defer releaseRoot()
	if err := ctx.Err(); err != nil {
		return s.restoreSealed(err)
	}
	parent := filepath.Dir(target.relativePath)
	if parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return s.restoreSealed(err)
		}
	}
	if info, e := root.Lstat(target.relativePath); e == nil {
		if err := s.verifyTarget(ctx, root, target.relativePath, info); err != nil {
			return s.restoreSealed(err)
		}
		return s.finish(stageCommitted)
	} else if !errors.Is(e, os.ErrNotExist) {
		return s.restoreSealed(e)
	}
	tmpName, err := stageTempName()
	if err != nil {
		return s.restoreSealed(err)
	}
	tmpPath := tmpName
	if parent != "." {
		tmpPath = filepath.Join(parent, tmpName)
	}
	if !s.reservedCommitFD {
		return s.restoreSealed(ErrStageState)
	}
	f, err := root.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return s.restoreSealed(err)
	}
	h1, h256, h512 := sha1.New(), sha256.New(), sha512.New()
	writer := io.MultiWriter(f, h1, h256, h512)
	n, copyErr := io.CopyBuffer(writer, contextReader{ctx: ctx, r: io.NewSectionReader(s.file, 0, s.receipt.Size)}, make([]byte, 32<<10))
	if copyErr == nil && n != s.receipt.Size {
		copyErr = errors.New("staged source size changed before commit")
	}
	measured := VerifiedReceipt{SHA1: hex.EncodeToString(h1.Sum(nil)), SHA256: hex.EncodeToString(h256.Sum(nil)), SHA512: hex.EncodeToString(h512.Sum(nil)), Size: n}
	if copyErr == nil && measured != s.receipt {
		copyErr = errors.New("staged source digest changed after seal")
	}
	if copyErr == nil {
		copyErr = f.Sync()
	}
	closeErr := f.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		cleanupErr := s.removeTargetTemp(root, target, tmpPath)
		return s.restoreSealed(errors.Join(fmt.Errorf("prepare staged file commit: %w", copyErr), cleanupErr))
	}
	if err := ctx.Err(); err != nil {
		cleanupErr := s.removeTargetTemp(root, target, tmpPath)
		return s.restoreSealed(errors.Join(err, cleanupErr))
	}
	if err := root.Link(tmpPath, target.relativePath); err != nil {
		if errors.Is(err, os.ErrExist) {
			if info, e := root.Lstat(target.relativePath); e == nil && s.verifyTarget(ctx, root, target.relativePath, info) == nil {
				rmErr := s.removeTargetTemp(root, target, tmpPath)
				if rmErr == nil {
					return s.finish(stageCommitted)
				}
				return s.restoreSealed(fmt.Errorf("target verified but commit temp cleanup failed: %w", rmErr))
			}
		}
		cleanupErr := s.removeTargetTemp(root, target, tmpPath)
		return s.restoreSealed(errors.Join(fmt.Errorf("publish staged file: %w", err), cleanupErr))
	}
	if err := s.removeTargetTemp(root, target, tmpPath); err != nil {
		return s.restoreSealed(fmt.Errorf("file published but temporary hard link cleanup failed: %w", err))
	}
	return s.finish(stageCommitted)
}

func (s *Stage) verifyTarget(ctx context.Context, root *os.Root, name string, info os.FileInfo) error {
	if !info.Mode().IsRegular() || info.Size() != s.receipt.Size {
		return ErrExistingFile
	}
	if !s.reservedVerifyFD {
		return ErrStageState
	}
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	h1, h256, h512 := sha1.New(), sha256.New(), sha512.New()
	n, copyErr := io.Copy(io.MultiWriter(h1, h256, h512), contextReader{ctx: ctx, r: f})
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	got := VerifiedReceipt{SHA1: hex.EncodeToString(h1.Sum(nil)), SHA256: hex.EncodeToString(h256.Sum(nil)), SHA512: hex.EncodeToString(h512.Sum(nil)), Size: n}
	if got != s.receipt {
		return ErrExistingFile
	}
	return nil
}

func stageTempName() (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	return ".mpack-stage-commit-v1-" + hex.EncodeToString(nonce[:]) + ".tmp", nil
}

func verifyExisting(ctx context.Context, root *os.Root, name string, info os.FileInfo, want VerifiedReceipt) error {
	if !info.Mode().IsRegular() || info.Size() != want.Size {
		return ErrExistingFile
	}
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	h1, h256, h512 := sha1.New(), sha256.New(), sha512.New()
	n, err := io.Copy(io.MultiWriter(h1, h256, h512), contextReader{ctx: ctx, r: f})
	if err != nil {
		return err
	}
	got := VerifiedReceipt{SHA1: hex.EncodeToString(h1.Sum(nil)), SHA256: hex.EncodeToString(h256.Sum(nil)), SHA512: hex.EncodeToString(h512.Sum(nil)), Size: n}
	if got != want {
		return ErrExistingFile
	}
	return nil
}

func (s *Stage) Discard() error { return s.DiscardContext(context.Background()) }

func (s *Stage) DiscardContext(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.state == stageCommitted || s.state == stageDiscarded {
		s.mu.Unlock()
		return nil
	}
	if s.state != stageOpen && s.state != stageSealed && s.state != stageCleanupPending {
		s.mu.Unlock()
		return ErrStageState
	}
	previous := s.state
	s.state = stageDiscarding
	for s.readers > 0 {
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.state = previous
			s.mu.Unlock()
			return ctx.Err()
		case <-changed:
		}
		s.mu.Lock()
	}
	s.mu.Unlock()
	if err := s.cleanupPendingTarget(ctx); err != nil {
		s.mu.Lock()
		s.state = stageCleanupPending
		s.mu.Unlock()
		return err
	}
	return s.finish(stageDiscarded)
}

func (s *Stage) rememberTargetTemp(target FileTarget, path string) {
	_, release, err := target.acquire()
	if err != nil {
		return
	}
	s.mu.Lock()
	copy := target
	s.pendingTarget = &copy
	s.pendingTemp = path
	s.pendingRelease = release
	s.mu.Unlock()
	s.op.stager.rememberPending(s)
}

func (s *Stage) cleanupPendingTarget(ctx context.Context) error {
	s.mu.Lock()
	target, path, heldRelease := s.pendingTarget, s.pendingTemp, s.pendingRelease
	s.mu.Unlock()
	if target == nil || path == "" {
		return nil
	}
	root, release, err := target.acquire()
	if err != nil {
		return err
	}
	defer release()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := root.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove pending target temp: %w", err)
	}
	s.mu.Lock()
	s.pendingTarget = nil
	s.pendingTemp = ""
	s.pendingRelease = nil
	s.mu.Unlock()
	if heldRelease != nil {
		heldRelease()
	}
	s.op.stager.forgetPending(s)
	return nil
}

func (s *Stage) removeTargetTemp(root *os.Root, target FileTarget, path string) error {
	err := root.Remove(path)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	s.rememberTargetTemp(target, path)
	return err
}

func (s *Stage) finish(state stageState) error {
	s.mu.Lock()
	f := s.file
	s.file = nil
	s.mu.Unlock()
	var closeErr error
	if f != nil {
		closeErr = f.Close()
	}
	for _, reserved := range []*bool{&s.reservedFD, &s.reservedCommitFD, &s.reservedVerifyFD} {
		if *reserved {
			s.op.stager.releaseFile()
			*reserved = false
		}
	}
	removeErr := os.Remove(s.path)
	if errors.Is(removeErr, os.ErrNotExist) {
		removeErr = nil
	}
	if removeErr != nil {
		s.mu.Lock()
		s.state = stageCleanupPending
		s.mu.Unlock()
		s.op.stager.rememberPending(s)
		return errors.Join(closeErr, fmt.Errorf("remove staged source: %w", removeErr))
	}
	s.mu.Lock()
	s.state = state
	scratch, buffer := s.reservedScratch, s.reservedBuffer
	s.reservedScratch, s.reservedBuffer = 0, 0
	s.mu.Unlock()
	s.op.mu.Lock()
	s.op.stages--
	s.op.mu.Unlock()
	s.op.stager.release(scratch, buffer)
	s.op.stager.forgetPending(s)
	return closeErr
}

func (s *Stage) restoreSealed(err error) error {
	s.mu.Lock()
	if s.state == stageCommitting {
		s.state = stageSealed
	}
	s.mu.Unlock()
	return err
}

func (s *Stager) release(scratch, buffer int64) {
	s.mu.Lock()
	s.used.ScratchBytes -= scratch
	s.used.BufferBytes -= buffer
	s.used.StageSlots--
	s.signalLocked()
	s.mu.Unlock()
}

func (s *Stager) rememberPending(stage *Stage) {
	s.mu.Lock()
	s.pending[stage] = struct{}{}
	s.mu.Unlock()
}
func (s *Stager) forgetPending(stage *Stage) { s.mu.Lock(); delete(s.pending, stage); s.mu.Unlock() }
func (s *Stager) retryPending(ctx context.Context) error {
	s.mu.Lock()
	stages := make([]*Stage, 0, len(s.pending))
	for stage := range s.pending {
		stages = append(stages, stage)
	}
	s.mu.Unlock()
	var errs []error
	for _, stage := range stages {
		if err := stage.DiscardContext(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

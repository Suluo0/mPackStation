package resourcefs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync/atomic"
)

// Relation is domain-defined evidence; the core never invents domain edges.
type Relation struct {
	Role, Target, Certainty, Kind string
	Slot, Alternative, Count      int
}

// Resource is a parsed summary. Full file bodies are loaded through Read.
type Resource struct {
	ID, KeyID, Kind, Registry, Name                    string
	Type, Availability, NameLocale                     string
	SourceID, SourceName, DefinitionID, DefinitionPath string
	File                                               File
	Relations                                          []Relation
}

// ParsedResource is a parser result, kept separate from a query summary.
// Definition is opaque domain data; the core does not interpret its format.
type ParsedResource struct {
	Resource
	Definition               []byte
	ParseState, RuntimeState string
}

// Parser interprets one file. Version must change when parsing semantics change.
type Parser interface {
	Version() string
	Supports(string) bool
	Parse(context.Context, File, []byte) ([]ParsedResource, error)
}

// ParserEnvironment is optional evidence for settings that affect parsing.
// The bytes must be stable JSON. A missing implementation means the
// environment is undeclared, not that the environment is empty and verified.
type ParserEnvironment interface {
	Environment() []byte
}

// ParseEnvironment is the immutable environment identity passed to a host
// store when the parser declares one.
type ParseEnvironment struct {
	JSON     []byte
	SHA256   string
	Declared bool
}

// ParseEnvironmentFor returns a validated copy of a parser's declared
// environment. Parsers without environment evidence return an undeclared value.
func ParseEnvironmentFor(parser Parser) (ParseEnvironment, error) {
	environmentParser, ok := parser.(ParserEnvironment)
	if !ok {
		return ParseEnvironment{}, nil
	}
	body := append([]byte(nil), environmentParser.Environment()...)
	if len(body) == 0 || !json.Valid(body) {
		return ParseEnvironment{}, ErrPath
	}
	digest := sha256.Sum256(body)
	return ParseEnvironment{JSON: body, SHA256: hex.EncodeToString(digest[:]), Declared: true}, nil
}

// EnvironmentParseStore is an optional host adapter that persists declared
// parser environment evidence alongside the parse run.
type EnvironmentParseStore interface {
	PublishFileWithEnvironment(context.Context, string, File, string, ParseEnvironment, []ParsedResource) error
}

// ParserBudget optionally narrows the amount of content loaded for a parser.
type ParserBudget interface{ MaxInputBytes() int64 }

// Filter is a host-defined indexed predicate. The core does not interpret
// domain fields, concepts or query syntax.
type Filter struct {
	Field, Text string
	Aliases     []string
}

// Query binds filters and pagination to the same published scope.
type Query struct {
	Kind, Text, Cursor, Generation                             string
	Registry, Locale, Source, RelatedTo, RelatedRegistry, Role string
	Namespace, FilterMode                                      string
	ParseState                                                 string
	Filters                                                    []Filter
	Aliases                                                    []string
	// Ordering and seek vocabulary belong to the host adapter, like Filters.
	OutputText        string
	Sort, Order, Seek string
	WithTotal         bool
	Position          *int   `json:",omitempty"`
	AtKey             string `json:",omitempty"`
	Limit             int
}

// Page contains summaries and generation-bound navigation. Total is optional
// and describes all matching resources, rather than only this page.
type Page struct {
	Resources                              []Resource
	Generation, NextCursor, PreviousCursor string
	Total                                  *int64
	Start, SelectionIndex                  *int
	Stale                                  bool
	Completeness                           string
}

// OperationRecord records idempotency and recovery without host-specific DTOs.
type OperationRecord struct {
	Operation       WriteOperation
	Complete        bool
	CleanupComplete bool
}

// Journal supplies durable file operations. Prepare must
// be idempotent or reject conflicting reuse. Complete must atomically register
// the new file version and its pending index event.
// No production in-memory fallback is provided by this package.
type Journal interface {
	Operation(context.Context, string, string) (OperationRecord, bool, error)
	Prepare(context.Context, string, WriteOperation) error
	Complete(context.Context, string, WriteOperation, File) error
	Pending(context.Context, string) ([]WriteOperation, error)
}

// WriteCleanupJournal acknowledges that a committed operation's private
// staging files have been removed. A host can retry pending cleanup later.
type WriteCleanupJournal interface {
	MarkWriteCleanup(context.Context, string, string) error
}

// ParseStore provides version-checked acceptance of one file's results.
// PublishFile must reject superseded input versions. Acceptance does not make a
// complete project view ready; old results may remain as historical evidence.
type ParseStore interface {
	PublishFile(context.Context, string, File, string, []ParsedResource) error
}

// IndexStore combines accepted parse results and queries over published views.
// Accepting one file does not imply the whole project view has been published.
type IndexStore interface {
	ParseStore
	Query(context.Context, string, Query) (Page, error)
}

// ParsingStore is a durable file journal and parse sink without query readiness.
type ParsingStore interface {
	Journal
	ParseStore
}

// Store combines a durable journal and an index adapter for an indexed project.
type Store interface {
	Journal
	IndexStore
}

// Project composes an explicitly authorized file root, parsers, and host store.
type Project struct {
	scope   string
	files   *Root
	journal Journal
	index   IndexStore
	sink    ParseStore
	parsers []Parser
	closed  atomic.Bool
}

// NewProject requires storage explicitly. Construction does not scan or index.
func NewProject(scope string, files *Root, store Store, parsers ...Parser) (*Project, error) {
	if store == nil {
		return nil, ErrPath
	}
	p, err := NewParsingProject(scope, files, store, parsers...)
	if err != nil {
		return nil, err
	}
	p.index = store
	return p, nil
}

// NewParsingProject adds an explicit parse sink to the durable file workflow.
// Query remains ErrNotReady. The host resolves and publishes the complete view.
func NewParsingProject(scope string, files *Root, store ParsingStore, parsers ...Parser) (*Project, error) {
	if store == nil {
		return nil, ErrPath
	}
	p, err := NewFileProject(scope, files, store)
	if err != nil {
		return nil, err
	}
	for _, parser := range parsers {
		if parser == nil || parser.Version() == "" {
			return nil, ErrPath
		}
	}
	p.sink = store
	p.parsers = append([]Parser(nil), parsers...)
	return p, nil
}

// NewFileProject opens the durable file workflow without claiming an index is
// available. IndexFile and Query return ErrNotReady; NewParsingProject adds
// parsing and NewProject also adds queries. Construction starts no work.
func NewFileProject(scope string, files *Root, journal Journal) (*Project, error) {
	if scope == "" || files == nil || journal == nil {
		return nil, ErrPath
	}
	return &Project{scope: scope, files: files, journal: journal}, nil
}

// Read loads one bounded file with an optional expected version.
func (p *Project) Read(ctx context.Context, name, expected string) (File, []byte, error) {
	if p.closed.Load() {
		return File{}, nil, ErrClosed
	}
	return p.files.Read(ctx, name, expected)
}

// Inspect checks one file's version without retaining its body.
func (p *Project) Inspect(ctx context.Context, name, expected string) (File, error) {
	if p.closed.Load() {
		return File{}, ErrClosed
	}
	return p.files.Inspect(ctx, name, expected)
}

// List reads one level of directory metadata without indexing or body loading.
func (p *Project) List(ctx context.Context, parent string) ([]Entry, error) {
	if p.closed.Load() {
		return nil, ErrClosed
	}
	return p.files.List(ctx, parent)
}

// Save stages bytes, persists intent, applies the operation, and atomically
// records the new file and pending indexing. It does not claim index readiness.
func (p *Project) Save(ctx context.Context, id, name, expected string, data []byte) (File, error) {
	if p.closed.Load() {
		return File{}, ErrClosed
	}
	if err := ValidatePath(name); err != nil {
		return File{}, err
	}
	if id == "" || !validRevision(expected) {
		return File{}, ErrPath
	}
	if err := ctx.Err(); err != nil {
		return File{}, err
	}
	old, found, err := p.journal.Operation(ctx, p.scope, id)
	if err != nil {
		return File{}, err
	}
	if found {
		op := old.Operation
		if op.Path != name || op.Before != expected || op.After != operationFingerprint(data) {
			return File{}, ErrConflict
		}
		if old.Complete {
			if !old.CleanupComplete {
				p.finishWrite(ctx, op)
			}
			return File{Path: op.Path, Revision: op.After, Size: op.Size}, nil
		}
		return p.complete(ctx, op, true)
	}
	op, err := p.files.PrepareWrite(ctx, id, name, expected, data)
	if err != nil {
		return File{}, err
	}
	if err = p.journal.Prepare(ctx, p.scope, op); err != nil {
		// A failed acknowledgement may have persisted the intent. Keep recovery
		// bytes, rather than deleting a journaled operation's only new content.
		return File{}, err
	}
	accepted, found, err := p.journal.Operation(ctx, p.scope, id)
	if err != nil {
		return File{}, err
	}
	if !found {
		return File{}, ErrNotReady
	}
	actual := accepted.Operation
	if actual.Path != op.Path || actual.Before != op.Before || actual.After != op.After {
		return File{}, ErrConflict
	}
	if actual.Temp != op.Temp {
		_ = p.files.FinishWrite(op)
	}
	if accepted.Complete {
		if !accepted.CleanupComplete {
			p.finishWrite(ctx, actual)
		}
		return File{Path: actual.Path, Revision: actual.After, Size: actual.Size}, nil
	}
	return p.complete(ctx, actual, false)
}

func (p *Project) complete(ctx context.Context, op WriteOperation, recovering bool) (File, error) {
	var f File
	var err error
	if recovering {
		f, err = p.files.RecoverWrite(ctx, op)
	} else {
		f, err = p.files.ApplyWrite(ctx, op)
	}
	if err != nil {
		return File{}, err
	}
	if err = p.journal.Complete(ctx, p.scope, op, f); err != nil {
		return File{}, err
	}
	// Failure to clean up must not turn a committed save into a failed save.
	// The host retains operation records to retry cleanup separately.
	p.finishWrite(ctx, op)
	return f, nil
}

func (p *Project) finishWrite(ctx context.Context, op WriteOperation) {
	if p.files.FinishWrite(op) == nil {
		if journal, ok := p.journal.(WriteCleanupJournal); ok {
			_ = journal.MarkWriteCleanup(ctx, p.scope, op.ID)
		}
	}
}

// Recover replays pending writes, moves and removals without starting expensive
// parsing. A host admits at most one unfinished operation per path, so writes are
// settled before moves: a move whose source is a staged file can only be judged once
// the write has decided whether that path holds its bytes. Removals come last for the
// same reason: a delete is only decidable once every earlier operation that could have
// put content at that path has been resolved.
func (p *Project) Recover(ctx context.Context) error {
	if p.closed.Load() {
		return ErrClosed
	}
	ops, err := p.journal.Pending(ctx, p.scope)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if _, err = p.complete(ctx, op, true); err != nil {
			return err
		}
	}
	if log, ok := p.journal.(RenameJournal); ok {
		renames, err := log.PendingRenames(ctx, p.scope)
		if err != nil {
			return err
		}
		for _, op := range renames {
			if _, err = p.completeRename(ctx, log, op, true); err != nil {
				return err
			}
		}
	}
	if log, ok := p.journal.(DeleteJournal); ok {
		deletes, err := log.PendingDeletes(ctx, p.scope)
		if err != nil {
			return err
		}
		for _, op := range deletes {
			if _, err = p.completeDelete(ctx, log, op, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// IndexFile parses one observed version and delegates atomic publication. A
// host task supplies cancellation/fencing through its context/store adapter.
func (p *Project) IndexFile(ctx context.Context, name string) error {
	if p.closed.Load() {
		return ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.sink == nil {
		return ErrNotReady
	}
	if err := ValidatePath(name); err != nil {
		return err
	}
	var parser Parser
	for _, candidate := range p.parsers {
		if candidate.Supports(name) {
			if parser != nil {
				return ErrConflict
			}
			parser = candidate
		}
	}
	if parser == nil {
		return ErrUnsupported
	}
	var f File
	var data []byte
	var err error
	if budget, ok := parser.(ParserBudget); ok {
		f, data, err = p.files.ReadBounded(ctx, name, "", budget.MaxInputBytes())
	} else {
		f, data, err = p.files.Read(ctx, name, "")
	}
	if err != nil {
		return err
	}
	resources, err := parser.Parse(ctx, f, data)
	if err != nil {
		return err
	}
	for i := range resources {
		if resources[i].ID == "" || resources[i].Kind == "" {
			return ErrPath
		}
		resources[i].File = f
	}
	current, err := p.files.Revision(ctx, name)
	if err != nil {
		return err
	}
	if current != f.Revision {
		return ErrConflict
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	parseEnvironment, err := ParseEnvironmentFor(parser)
	if err != nil {
		return err
	}
	if environmentStore, ok := p.sink.(EnvironmentParseStore); ok {
		return environmentStore.PublishFileWithEnvironment(ctx, p.scope, f, parser.Version(), parseEnvironment, resources)
	}
	return p.sink.PublishFile(ctx, p.scope, f, parser.Version(), resources)
}

// Query reads existing indexed summaries. It never implicitly scans or parses.
func (p *Project) Query(ctx context.Context, q Query) (Page, error) {
	if p.closed.Load() {
		return Page{}, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	if p.index == nil {
		return Page{}, ErrNotReady
	}
	if q.Limit == 0 {
		q.Limit = 60
	}
	if q.Limit < 1 || q.Limit > 200 {
		return Page{}, ErrPath
	}
	return p.index.Query(ctx, p.scope, q)
}

// Close releases the file root owned by this project. Background tasks must be
// stopped by the host before closing; this package starts no hidden goroutines.
func (p *Project) Close() error { p.closed.Store(true); return p.files.Close() }

// IsConflict classifies both ordinary revision and recovery conflicts.
func IsConflict(err error) bool {
	return errors.Is(err, ErrConflict) || errors.Is(err, ErrRecoveryConflict)
}

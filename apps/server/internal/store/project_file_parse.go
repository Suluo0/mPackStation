package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// ErrParseLeaseLost prevents a superseded worker from accepting file results.
var ErrParseLeaseLost = errors.New("project parse task lease lost")

// ProjectParseLease is supplied by the existing queue, never by HTTP input.
type ProjectParseLease struct {
	TaskID, Owner         string
	Epoch, ConfigRevision int64
}

// ProjectParseStore accepts one file's definitions in the existing parse model.
// It deliberately supplies no Query: the complete view is published separately.
type ProjectParseStore struct {
	*ProjectFileJournal
	lease ProjectParseLease
}

var _ resourcefs.ParsingStore = (*ProjectParseStore)(nil)

// NewProjectParseStore requires a concrete queue execution and captured config.
func NewProjectParseStore(journal *ProjectFileJournal, lease ProjectParseLease) (*ProjectParseStore, error) {
	if journal == nil || lease.TaskID == "" || lease.Owner == "" || lease.Epoch < 1 || lease.ConfigRevision < 1 {
		return nil, ErrInvalidArgument
	}
	return &ProjectParseStore{ProjectFileJournal: journal, lease: lease}, nil
}

func (s *ProjectParseStore) guard(ctx context.Context, r *Repository) error {
	var owned int
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE id=? AND pack_id=? AND kind='index' AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, s.lease.TaskID, s.packID, s.lease.Owner, s.lease.Epoch, s.now().UnixMilli()).Scan(&owned); err != nil {
		return err
	}
	if owned != 1 {
		return ErrParseLeaseLost
	}
	revision, err := r.GetPackConfigRevision(ctx, s.packID)
	if err != nil {
		return err
	}
	if revision != s.lease.ConfigRevision {
		return resourcefs.ErrConflict
	}
	return nil
}

// PublishFile atomically records an input-checked candidate parse and associates
// its pending file events. This does not advance a catalog generation or infer
// that a physical project path is enabled by Minecraft.
func (s *ProjectParseStore) PublishFile(ctx context.Context, scope string, f resourcefs.File, version string, resources []resourcefs.ParsedResource) error {
	return s.PublishFileWithEnvironment(ctx, scope, f, version, resourcefs.ParseEnvironment{}, resources)
}

// PublishFileWithEnvironment records the parser's explicit environment with
// the immutable run. An undeclared environment remains empty and cannot match
// an MC source that requires a declared environment.
func (s *ProjectParseStore) PublishFileWithEnvironment(ctx context.Context, scope string, f resourcefs.File, version string, environment resourcefs.ParseEnvironment, resources []resourcefs.ParsedResource) error {
	if resourcefs.ValidatePath(f.Path) != nil || version == "" || len(version) > 256 || len(resources) > 10000 {
		return ErrInvalidArgument
	}
	if environment.Declared {
		if len(environment.JSON) == 0 || !json.Valid(environment.JSON) || len(environment.SHA256) != 64 {
			return ErrInvalidArgument
		}
		digest := sha256.Sum256(environment.JSON)
		if environment.SHA256 != hex.EncodeToString(digest[:]) {
			return ErrInvalidArgument
		}
	} else if len(environment.JSON) != 0 || environment.SHA256 != "" {
		return ErrInvalidArgument
	}
	defs := make([]ScopedDefinition, 0, len(resources))
	seen := map[string]bool{}
	for _, p := range resources {
		if p.ID == "" || p.Kind == "" || p.Registry == "" || p.File.Path != f.Path || p.File.Revision != f.Revision || !json.Valid(p.Definition) {
			return ErrInvalidArgument
		}
		key := p.Kind + "\x00" + p.Registry + "\x00" + p.ID
		if seen[key] {
			return ErrInvalidArgument
		}
		seen[key] = true
		state, runtime := p.ParseState, p.RuntimeState
		if state == "" {
			state = "parsed"
		}
		if runtime == "" {
			runtime = "static"
		}
		if state != "parsed" && state != "partial" && state != "unsupported" && state != "invalid" {
			return ErrInvalidArgument
		}
		if runtime != "static" && runtime != "dynamic" && runtime != "unknown" {
			return ErrInvalidArgument
		}
		defs = append(defs, ScopedDefinition{KeyID: NewScopedID("key", s.packID, key), Kind: p.Kind, Registry: p.Registry, ResourceKey: p.ID, ArchivePath: f.Path, Payload: json.RawMessage(p.Definition), ParseStatus: state, RuntimeStatus: runtime})
	}
	return s.repo.WithTx(ctx, func(tx *Repository) error {
		if err := s.authorize(ctx, tx, scope, false); err != nil {
			return err
		}
		if err := s.guard(ctx, tx); err != nil {
			return err
		}
		var fileID, sourceID, sha string
		var size int64
		err := tx.db.QueryRowContext(ctx, `SELECT e.file_id,e.source_id,f.sha256,f.size_bytes FROM project_file_entries e JOIN file_objects f ON f.id=e.file_id JOIN source_inputs i ON i.pack_id=e.pack_id AND i.source_id=e.source_id AND i.input_no=0 AND i.file_id=e.file_id AND i.logical_path=e.path WHERE e.pack_id=? AND e.root_id=? AND e.path=?`, s.packID, s.rootID, f.Path).Scan(&fileID, &sourceID, &sha, &size)
		if errors.Is(err, sql.ErrNoRows) {
			return resourcefs.ErrConflict
		}
		if err != nil {
			return err
		}
		if sha != f.Revision || size != f.Size {
			return resourcefs.ErrConflict
		}
		var runID string
		err = tx.db.QueryRowContext(ctx, `SELECT run_id FROM project_file_parses WHERE pack_id=? AND root_id=? AND path=? AND file_id=? AND parser_version=?`, s.packID, s.rootID, f.Path, fileID, version).Scan(&runID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if errors.Is(err, sql.ErrNoRows) {
			// Deletion retires the entry's cache binding but preserves immutable
			// runs. Recreating the same path and bytes is a new configuration.
			// Retries still find the binding above, even after unrelated edits.
			runID = NewScopedID("project-parse", s.packID, s.rootID+"\x00"+f.Path+"\x00"+f.Revision+"\x00"+version+"\x00"+strconv.FormatInt(s.lease.ConfigRevision, 10))
			for i := range defs {
				defs[i].ID = NewScopedID("definition", s.packID, runID+"\x00"+defs[i].KeyID)
			}
			at := s.now().UnixMilli()
			p := ScopedParse{PackID: s.packID, RunID: runID, SourceID: sourceID, TaskID: s.lease.TaskID, ParserVersion: version, Environment: append(json.RawMessage(nil), environment.JSON...), EnvironmentSHA256: environment.SHA256, ConfigRevision: s.lease.ConfigRevision, InputSHA256: f.Revision, LogicalPath: f.Path, FileRole: "primary", File: PackScopedFile{ID: fileID, SHA256: f.Revision, SizeBytes: f.Size, Verified: true}, Definitions: defs, CreatedAt: at}
			if err = tx.persistScopedParse(ctx, p); err != nil {
				return err
			}
			if _, err = tx.db.ExecContext(ctx, `INSERT INTO project_file_parses(pack_id,root_id,path,file_id,parser_version,run_id,created_at) VALUES(?,?,?,?,?,?,?)`, s.packID, s.rootID, f.Path, fileID, version, runID, at); err != nil {
				return err
			}
			if _, err = tx.db.ExecContext(ctx, `UPDATE pack_content_sources SET descriptor=json_set(descriptor,'$.resource_indexed',?) WHERE pack_id=? AND id=?`, len(defs) > 0, s.packID, sourceID); err != nil {
				return err
			}
			if err = tx.AddOutbox(ctx, NewScopedID("outbox", s.packID, "project-parse/"+runID), s.packID, "project_file", s.rootID+"/"+f.Path, "project_file_parsed", map[string]string{"root_id": s.rootID, "path": f.Path, "revision": f.Revision, "parser_version": version, "run_id": runID}, at); err != nil {
				return err
			}
		}
		_, err = tx.db.ExecContext(ctx, `UPDATE project_file_changes SET parse_run_id=? WHERE pack_id=? AND root_id=? AND path=? AND file_id=? AND status='pending'`, runID, s.packID, s.rootID, f.Path, fileID)
		return err
	})
}

// UnparsedProjectChange is a durable version-specific job input.
type UnparsedProjectChange struct {
	PackID, RootID, Path, Revision string
	Sequence                       int64
}

// ListUnparsedProjectChanges streams pending input metadata in bounded pages.
// Older writes are retained as superseded evidence when a newer entry exists.
func (r *Repository) ListUnparsedProjectChanges(ctx context.Context, after int64, limit int) ([]UnparsedProjectChange, error) {
	return r.listUnparsedProjectChanges(ctx, after, limit, false)
}

// ListProjectIndexRecovery finds pending changes after local delivery, as well
// as legacy changes with no outbox event. A live undelivered event still owns
// its atomic queue submission and may not be bypassed.
func (r *Repository) ListProjectIndexRecovery(ctx context.Context, after int64, limit int) ([]UnparsedProjectChange, error) {
	return r.listUnparsedProjectChanges(ctx, after, limit, true)
}

func (r *Repository) listUnparsedProjectChanges(ctx context.Context, after int64, limit int, deliveredOnly bool) ([]UnparsedProjectChange, error) {
	if after < 0 || limit < 1 || limit > 200 {
		return nil, ErrInvalidArgument
	}
	query := `SELECT c.pack_id,c.root_id,c.path,f.sha256,c.sequence FROM project_file_changes c JOIN file_objects f ON f.id=c.file_id WHERE c.status='pending' AND c.parse_run_id IS NULL AND c.sequence>?`
	if deliveredOnly {
		query += ` AND NOT EXISTS(SELECT 1 FROM outbox_events o
WHERE o.pack_id=c.pack_id AND CAST(json_extract(o.payload,'$.sequence') AS INTEGER)=c.sequence
  AND o.delivered_at IS NULL AND o.last_error_code<>'` + projectIndexInvalidOutbox + `' AND o.aggregate_type='project-file'
  AND o.event_type IN ('project.file.changed','project.file.moved','project.file.observed'))`
	}
	rows, err := r.db.QueryContext(ctx, query+` ORDER BY c.sequence LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]UnparsedProjectChange, 0)
	for rows.Next() {
		var c UnparsedProjectChange
		if err = rows.Scan(&c.PackID, &c.RootID, &c.Path, &c.Revision, &c.Sequence); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ProjectFileChange verifies a durable job input independently of its payload.
func (r *Repository) ProjectFileChange(ctx context.Context, packID, rootID string, sequence int64) (UnparsedProjectChange, error) {
	var c UnparsedProjectChange
	err := r.db.QueryRowContext(ctx, `SELECT c.pack_id,c.root_id,c.path,f.sha256,c.sequence FROM project_file_changes c JOIN file_objects f ON f.id=c.file_id WHERE c.pack_id=? AND c.root_id=? AND c.sequence=?`, packID, rootID, sequence).Scan(&c.PackID, &c.RootID, &c.Path, &c.Revision, &c.Sequence)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// SupersedeProjectChange only retires an event if its version is no longer the
// current entry. The live task lease is checked in the same write transaction.
func (s *ProjectParseStore) SupersedeProjectChange(ctx context.Context, sequence int64) (bool, error) {
	changed := false
	err := s.repo.WithTx(ctx, func(tx *Repository) error {
		if err := s.guard(ctx, tx); err != nil {
			return err
		}
		// Already retired events and missing entries are obsolete too. A move or
		// deletion can commit after submission but before this task obtains a lease.
		if err := tx.db.QueryRowContext(ctx, `SELECT c.status='superseded' OR NOT EXISTS(SELECT 1 FROM project_file_entries e WHERE e.pack_id=c.pack_id AND e.root_id=c.root_id AND e.path=c.path AND e.file_id=c.file_id) FROM project_file_changes c WHERE c.pack_id=? AND c.root_id=? AND c.sequence=?`, s.packID, s.rootID, sequence).Scan(&changed); err != nil {
			return err
		}
		if !changed {
			return nil
		}
		_, err := tx.db.ExecContext(ctx, `UPDATE project_file_changes SET status='superseded' WHERE pack_id=? AND root_id=? AND sequence=? AND status='pending'`, s.packID, s.rootID, sequence)
		return err
	})
	return changed, err
}

// ProjectRoot returns only an existing explicitly authorized binding.
func (r *Repository) ProjectRoot(ctx context.Context, packID, rootID string) (ProjectRootRecord, error) {
	root := ProjectRootRecord{PackID: packID, ID: rootID}
	err := r.db.QueryRowContext(ctx, `SELECT directory,writable,created_at FROM project_roots WHERE pack_id=? AND id=?`, packID, rootID).Scan(&root.Directory, &root.Writable, &root.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return root, ErrNotFound
	}
	return root, err
}

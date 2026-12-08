package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// CanRecreateVCSContent prevents a historical ID or slug claiming another object.
func (r *Repository) CanRecreateVCSContent(ctx context.Context, packID, id, kind, slug string) (bool, error) {
	var occupied bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM content_documents WHERE id=? OR (pack_id=? AND kind=? AND slug=?))`, id, packID, kind, slug).Scan(&occupied)
	return !occupied, err
}

// CanRecreateVCSQuest checks both the global book ID and the one-book pack slot.
func (r *Repository) CanRecreateVCSQuest(ctx context.Context, packID, id string) (bool, error) {
	var occupied bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM quest_books WHERE id=? OR pack_id=?)`, id, packID).Scan(&occupied)
	return !occupied, err
}

// RecreateVCSContent restores only identity and a fresh draft, never old active
// pointers or physical revision IDs. It must join the selected restore batch.
func (r *Repository) RecreateVCSContent(ctx context.Context, doc ContentDocumentRecord, rev ContentRevisionRecord, requestID string) error {
	if _, ok := r.db.(*sql.Tx); !ok {
		return errors.New("VCS recreation requires transaction")
	}
	free, err := r.CanRecreateVCSContent(ctx, doc.PackID, doc.ID, doc.Kind, doc.Slug)
	if err != nil {
		return err
	}
	if !free {
		return ErrConflict
	}
	doc.ActiveRevisionID = ""
	rev.DocumentID, rev.Revision, rev.State, rev.SourceRevisionID = doc.ID, 1, "draft", ""
	return r.CreateContentDocument(ctx, doc, rev, requestID)
}

// RecreateVCSQuestHeader reserves the original book identity before the existing
// graph-save service appends a new draft, within the same outer transaction.
func (r *Repository) RecreateVCSQuestHeader(ctx context.Context, packID, id string, at int64) error {
	if _, ok := r.db.(*sql.Tx); !ok {
		return errors.New("VCS recreation requires transaction")
	}
	free, err := r.CanRecreateVCSQuest(ctx, packID, id)
	if err != nil {
		return err
	}
	if !free {
		return ErrConflict
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO quest_books(id,pack_id,active_revision_id,created_at,updated_at) VALUES(?,?,NULL,?,?)`, id, packID, at, at)
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

// RestoreContentDraft appends a Git-derived draft and restores its display title.
// Existing revisions and the active revision remain unchanged. It participates
// in an outer batch transaction when supplied a transaction repository.
func (r *Repository) RestoreContentDraft(ctx context.Context, packID, documentID, kind, slug, title string, expected int, rev ContentRevisionRecord, requestID string) error {
	return r.restoreSnapshotContentDraft(ctx, packID, documentID, kind, slug, title, expected, rev, requestID, "content.git_restore")
}

// RestoreBackupContentDraft uses the same append-only draft rules with backup evidence.
func (r *Repository) RestoreBackupContentDraft(ctx context.Context, packID, documentID, kind, slug, title string, expected int, rev ContentRevisionRecord, requestID string) error {
	return r.restoreSnapshotContentDraft(ctx, packID, documentID, kind, slug, title, expected, rev, requestID, "content.backup_restore")
}

func (r *Repository) restoreSnapshotContentDraft(ctx context.Context, packID, documentID, kind, slug, title string, expected int, rev ContentRevisionRecord, requestID, action string) error {
	return r.WithTx(ctx, func(tx *Repository) error {
		doc, current, err := tx.GetContentDocument(ctx, packID, documentID)
		if err != nil {
			return err
		}
		if current.Revision != expected || doc.Kind != kind || doc.Slug != slug {
			return fmt.Errorf("%w: Git restore document changed", ErrConflict)
		}
		rev.DocumentID, rev.Revision, rev.State = documentID, current.Revision+1, "draft"
		if _, err := tx.db.ExecContext(ctx, `INSERT INTO content_revisions(id,document_id,revision,state,payload,created_at) VALUES (?,?,?,?,?,?)`, rev.ID, documentID, rev.Revision, rev.State, rev.Payload, rev.CreatedAt); err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `UPDATE content_documents SET title=?,updated_at=? WHERE id=? AND pack_id=?`, title, rev.CreatedAt, documentID, packID); err != nil {
			return err
		}
		return addP6Evidence(ctx, tx, packID, requestID, rev.CreatedAt, "content", action, "content_document", documentID, "content.draft_saved", map[string]any{"document_id": documentID, "revision_id": rev.ID})
	})
}

// RecordVCSRestore records the source commit and selected files in the same
// transaction as their drafts. SQL failures abort the complete restore batch.
func (r *Repository) RecordVCSRestore(ctx context.Context, packID, commit string, paths []string, requestID string, at int64) error {
	if _, ok := r.db.(*sql.Tx); !ok {
		return errors.New("VCS restore evidence requires transaction")
	}
	return addP6Evidence(ctx, r, packID, requestID, at, "content", "vcs.restore", "pack", packID, "vcs.restored", map[string]any{"commit": commit, "paths": paths})
}

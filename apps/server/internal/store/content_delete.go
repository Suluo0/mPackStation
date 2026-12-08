package store

import (
	"context"
	"database/sql"
	"errors"
)

// DeleteContentDocument removes one scoped document and cascading revisions.
// The backup receipt and activity/outbox/audit are committed with the deletion.
func (r *Repository) DeleteContentDocument(ctx context.Context, packID, id string, expected int, backup, externalBackup, requestID string, at int64) error {
	return r.WithTx(ctx, func(tx *Repository) error {
		doc, current, err := tx.GetContentDocument(ctx, packID, id)
		if err != nil {
			return err
		}
		if current.Revision != expected {
			return ErrConflict
		}
		if _, err := tx.db.ExecContext(ctx, `DELETE FROM content_documents WHERE pack_id=? AND id=?`, packID, id); err != nil {
			return err
		}
		return addP6Evidence(ctx, tx, packID, requestID, at, "content", "content.delete", "content_document", id, "content.deleted", map[string]any{"document_id": id, "revision": expected, "backup": backup, "external_backup": externalBackup, "label": doc.Title})
	})
}

// DeleteQuestBook deletes only the expected book identity and latest revision.
func (r *Repository) DeleteQuestBook(ctx context.Context, packID, id string, expected int, backup, externalBackup, requestID string, at int64) error {
	return r.WithTx(ctx, func(tx *Repository) error {
		var currentID, label string
		var revision int
		err := tx.db.QueryRowContext(ctx, `SELECT b.id,COALESCE(MAX(v.revision),0),COALESCE((SELECT json_extract(meta,'$.title') FROM quest_revisions WHERE quest_book_id=b.id ORDER BY revision DESC LIMIT 1),'任务书') FROM quest_books b LEFT JOIN quest_revisions v ON v.quest_book_id=b.id WHERE b.pack_id=? GROUP BY b.id`, packID).Scan(&currentID, &revision, &label)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if currentID != id || revision != expected {
			return ErrConflict
		}
		if _, err := tx.db.ExecContext(ctx, `DELETE FROM quest_books WHERE pack_id=? AND id=?`, packID, id); err != nil {
			return err
		}
		return addP6Evidence(ctx, tx, packID, requestID, at, "quest", "quest.delete", "quest_book", id, "quest.deleted", map[string]any{"book_id": id, "revision": expected, "backup": backup, "external_backup": externalBackup, "label": label})
	})
}

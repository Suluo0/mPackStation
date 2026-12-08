package store

import (
	"context"
	"errors"
	"time"
)

// CatalogPublicationAuthority identifies the call capability for a catalog
// publication. Task publications are fenced against the live queue lease;
// direct rebuilds must opt into the explicit Direct capability.
type CatalogPublicationAuthority struct {
	mode           catalogAuthorityMode
	packID         string
	configRevision int64
	taskID         string
	owner          string
	epoch          int64
}

type catalogAuthorityMode uint8

const (
	catalogAuthorityInvalid catalogAuthorityMode = iota
	catalogAuthorityDirect
	catalogAuthorityTask
)

// ErrCatalogPublicationLeaseLost means a task no longer owns the publication.
var ErrCatalogPublicationLeaseLost = errors.New("catalog publication task lease lost")

// DirectCatalogPublication grants the explicit synchronous rebuild path.
func DirectCatalogPublication(packID string, configRevision int64) CatalogPublicationAuthority {
	return CatalogPublicationAuthority{mode: catalogAuthorityDirect, packID: packID, configRevision: configRevision}
}

// TaskCatalogPublication binds publication to one queue execution.
func TaskCatalogPublication(packID string, configRevision int64, taskID, owner string, epoch int64) CatalogPublicationAuthority {
	return CatalogPublicationAuthority{mode: catalogAuthorityTask, packID: packID, configRevision: configRevision, taskID: taskID, owner: owner, epoch: epoch}
}

func (a CatalogPublicationAuthority) validate(packID string, configRevision int64) error {
	if a.packID != packID || a.configRevision != configRevision || a.configRevision < 1 {
		return ErrInvalidArgument
	}
	if a.mode == catalogAuthorityDirect && a.taskID == "" && a.owner == "" && a.epoch == 0 {
		return nil
	}
	if a.mode == catalogAuthorityTask && a.taskID != "" && a.owner != "" && a.epoch > 0 {
		return nil
	}
	return ErrInvalidArgument
}

func (r *Repository) checkCatalogPublicationAuthority(ctx context.Context, packID string, configRevision int64, authority CatalogPublicationAuthority) error {
	if err := authority.validate(packID, configRevision); err != nil {
		return err
	}
	if authority.mode == catalogAuthorityDirect {
		return nil
	}
	var owned int
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM tasks t JOIN packs p ON p.id=t.pack_id WHERE t.id=? AND t.pack_id=? AND t.kind='catalog_init' AND t.status='running' AND t.lease_owner=? AND t.lease_epoch=? AND t.lease_expires_at>? AND p.config_revision=?`, authority.taskID, packID, authority.owner, authority.epoch, time.Now().UnixMilli(), configRevision).Scan(&owned)
	if err != nil {
		return err
	}
	if owned != 1 {
		return errors.Join(ErrConflict, ErrCatalogPublicationLeaseLost)
	}
	return nil
}

// SetCatalogBuildStateForExecution updates package status only while the
// supplied catalog task still owns its live lease.
func (r *Repository) SetCatalogBuildStateForExecution(ctx context.Context, packID string, configRevision int64, status, message string, authority CatalogPublicationAuthority) error {
	if authority.mode != catalogAuthorityTask {
		return ErrInvalidArgument
	}
	return r.WithTx(ctx, func(tx *Repository) error {
		if err := tx.checkCatalogPublicationAuthority(ctx, packID, configRevision, authority); err != nil {
			return err
		}
		changed, err := tx.db.ExecContext(ctx, `UPDATE pack_catalog_state SET build_status=?,last_error=? WHERE pack_id=? AND (?<>'failed' OR build_status IN('running','queued'))`, status, message, packID, status)
		if err != nil {
			return err
		}
		count, err := changed.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrConflict
		}
		return nil
	})
}

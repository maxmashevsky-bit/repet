package store

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Store) expireChatFileDrafts(ctx context.Context) error {
	// A batch takes usage locks for one organization. Holding file row locks
	// before accounting matches uploads and cancellations.
	_, err := s.db.Exec(ctx, `with oldest as (
		select organization_id from chat_files
		where attached_at is null and expires_at<=statement_timestamp()
		order by expires_at limit 1
	), expired as (
		select f.id from chat_files f join oldest o on o.organization_id=f.organization_id
		where f.attached_at is null and f.expires_at<=statement_timestamp()
		order by f.expires_at,f.id limit 100 for update of f skip locked
	), removed as (
		delete from chat_files f using expired where f.id=expired.id returning f.object_key
	) insert into chat_file_removals(object_key) select object_key from removed on conflict do nothing`)
	return err
}

func (s *Store) removeUnreferencedAttachmentObject(ctx context.Context, tx pgx.Tx, key string) error {
	var referenced bool
	err := tx.QueryRow(ctx, `select exists(
		select 1 from chat_files where object_key=$1
		union all select 1 from pdf_imports where source_key=$1
		union all select 1 from pdf_assets where object_key=$1
	)`, key).Scan(&referenced)
	if err != nil || referenced {
		return err
	}
	err = s.objects.Delete(ctx, key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) removeQueuedChatFiles(ctx context.Context) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `select object_key from chat_file_removals
		where retry_at<=statement_timestamp() order by retry_at,object_key limit 100 for update skip locked`)
	if err != nil {
		return err
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var removeErr error
	for _, key := range keys {
		if err = s.removeUnreferencedAttachmentObject(ctx, tx, key); err != nil {
			removeErr = err
			if _, err = tx.Exec(ctx, `update chat_file_removals set retry_at=clock_timestamp()+interval '1 minute' where object_key=$1`, key); err != nil {
				return err
			}
			continue
		}
		if _, err = tx.Exec(ctx, `delete from chat_file_removals where object_key=$1`, key); err != nil {
			return err
		}
	}
	return errors.Join(tx.Commit(ctx), removeErr)
}

func (s *Store) tryChatFileRemovals(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_ = s.removeQueuedChatFiles(ctx)
}

func (s *Store) RunChatFileRemovals(ctx context.Context, log *slog.Logger) {
	if s.objects == nil {
		return
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		removalCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		expireErr := s.expireChatFileDrafts(removalCtx)
		removeErr := s.removeQueuedChatFiles(removalCtx)
		cancel()
		if (expireErr != nil || removeErr != nil) && ctx.Err() == nil {
			log.Warn("could not clean up cancelled or expired draft chat attachments")
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

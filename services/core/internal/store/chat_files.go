package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/chatfiles"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

const chatFileColumns = `id::text,filename,content_type,size_bytes`
const chatFileQuota int64 = 50 << 20
const chatFileCount = 100

func (s *Store) UploadChatFile(ctx context.Context, actor domain.User, conv, name string, source []byte, requestID string) (domain.ChatFile, error) {
	var out domain.ChatFile
	if !platform.ValidUUID(requestID) {
		return out, apperr.ErrBadRequest
	}
	if err := s.authorizeConversation(ctx, actor, conv); err != nil {
		return out, err
	}
	if s.objects == nil {
		return out, apperr.ErrInvalidState
	}
	content, err := chatfiles.Normalize(name, source)
	if err != nil {
		return out, apperr.ErrBadRequest
	}
	hash := sha256.Sum256(source)
	sourceHash := hex.EncodeToString(hash[:])
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	// Serialize quota, retry and cleanup for this owner across all conversations.
	if _, err = tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,1521))`, actor.ID); err != nil {
		return out, err
	}
	if _, err = lockConversationRelation(ctx, tx, actor, conv); err != nil {
		return out, err
	}
	if err = s.cleanupChatFiles(ctx, tx, actor); err != nil {
		return out, err
	}
	var previousHash, previousConv string
	err = tx.QueryRow(ctx, `select `+chatFileColumns+`,source_hash,conversation_id::text from chat_files
		where owner_id=$1 and request_id=$2 and organization_id=$3`, actor.ID, requestID, actor.OrganizationID).Scan(&out.ID, &out.Filename, &out.ContentType, &out.Size, &previousHash, &previousConv)
	if err == nil {
		if previousHash != sourceHash || previousConv != conv || out.Filename != content.Filename {
			return domain.ChatFile{}, apperr.ErrConflict
		}
		if err = tx.Commit(ctx); err != nil {
			return domain.ChatFile{}, catalogError(err)
		}
		s.tryChatFileRemovals(ctx)
		return out, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	var used int64
	var count int
	if err = tx.QueryRow(ctx, `select coalesce(sum(size_bytes),0),count(*) from chat_files where owner_id=$1`, actor.ID).Scan(&used, &count); err != nil {
		return out, err
	}
	if count >= chatFileCount || used+int64(len(content.Bytes)) > chatFileQuota {
		return out, apperr.ErrInvalidState
	}
	object, err := s.objects.Put(ctx, bytes.NewReader(content.Bytes), chatfiles.MaxBytes)
	if err != nil {
		return out, err
	}
	committed := false
	defer func() {
		if !committed {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = tx.Rollback(cleanup)
			s.discardUnrecordedChatObject(cleanup, actor.ID, object.Key)
		}
	}()
	id, err := platform.NewUUID()
	if err != nil {
		return out, err
	}
	err = tx.QueryRow(ctx, `insert into chat_files(id,organization_id,conversation_id,owner_id,request_id,filename,content_type,size_bytes,object_key,source_hash)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
 returning `+chatFileColumns, id, actor.OrganizationID, conv, actor.ID, requestID, content.Filename, content.Type, object.Size, object.Key, sourceHash).Scan(&out.ID, &out.Filename, &out.ContentType, &out.Size)
	if err != nil {
		return domain.ChatFile{}, catalogError(err)
	}
	if err = insertAudit(ctx, tx, actor, "chat_file.uploaded", "chat_file", out.ID, map[string]any{"size": out.Size, "policy": "cdr-v1"}); err != nil {
		return domain.ChatFile{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return domain.ChatFile{}, catalogError(err)
	}
	committed = true
	s.tryChatFileRemovals(ctx)
	return out, nil
}

func (s *Store) discardUnrecordedChatObject(ctx context.Context, owner, key string) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	// Resolves a lost COMMIT acknowledgement before testing the key.
	if _, err = tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,1521))`, owner); err != nil {
		return
	}
	_ = s.removeUnreferencedAttachmentObject(ctx, tx, key)
}

func (s *Store) cleanupChatFiles(ctx context.Context, tx pgx.Tx, actor domain.User) error {
	_, err := tx.Exec(ctx, `with expired as (
		select id from chat_files where owner_id=$1 and organization_id=$2 and attached_at is null
		and expires_at<=clock_timestamp() order by expires_at limit 100 for update
	), removed as (
		delete from chat_files f using expired where f.id=expired.id returning f.object_key
	) insert into chat_file_removals(object_key) select object_key from removed on conflict do nothing`, actor.ID, actor.OrganizationID)
	return err
}

func (s *Store) DeleteChatFile(ctx context.Context, actor domain.User, conv, id string) error {
	if !platform.ValidUUID(id) {
		return apperr.ErrBadRequest
	}
	if err := s.authorizeConversation(ctx, actor, conv); err != nil {
		return err
	}
	if s.objects == nil {
		return apperr.ErrInvalidState
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = lockConversationRelation(ctx, tx, actor, conv); err != nil {
		return err
	}
	var key string
	if err = tx.QueryRow(ctx, `delete from chat_files where id=$1 and conversation_id=$2 and owner_id=$3
		and organization_id=$4 and attached_at is null returning object_key`, id, conv, actor.ID, actor.OrganizationID).Scan(&key); err != nil {
		return catalogError(err)
	}
	if _, err = tx.Exec(ctx, `insert into chat_file_removals(object_key) values($1) on conflict do nothing`, key); err != nil {
		return err
	}
	if err = insertAudit(ctx, tx, actor, "chat_file.deleted", "chat_file", id, nil); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	s.tryChatFileRemovals(ctx)
	return nil
}

func (s *Store) OpenChatFile(ctx context.Context, actor domain.User, conv, id string) (domain.ChatFile, io.ReadCloser, error) {
	var out domain.ChatFile
	if !platform.ValidUUID(id) {
		return out, nil, apperr.ErrBadRequest
	}
	if err := s.authorizeConversation(ctx, actor, conv); err != nil {
		return out, nil, err
	}
	if s.objects == nil {
		return out, nil, apperr.ErrInvalidState
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return out, nil, err
	}
	defer tx.Rollback(ctx)
	var key string
	err = tx.QueryRow(ctx, `select f.id::text,f.filename,f.content_type,f.size_bytes,f.object_key
		from chat_files f join conversations c on c.id=f.conversation_id join relations r on `+conversationTeachingRelation+`
		where f.id=$1 and c.id=$2 and c.organization_id=$3 and f.organization_id=$3
		and $4 in(c.tutor_id,c.student_id) and (f.attached_at is not null or (f.owner_id=$4 and f.expires_at>clock_timestamp()))`,
		id, conv, actor.OrganizationID, actor.ID).Scan(&out.ID, &out.Filename, &out.ContentType, &out.Size, &key)
	if err != nil {
		return out, nil, catalogError(err)
	}
	reader, err := s.objects.Open(ctx, key)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil, apperr.ErrNotFound
	}
	if err != nil {
		return out, nil, err
	}
	if err = insertAudit(ctx, tx, actor, "chat_file.downloaded", "chat_file", id, nil); err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		_ = reader.Close()
		return out, nil, err
	}
	return out, reader, nil
}

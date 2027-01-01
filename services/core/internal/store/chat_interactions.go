package store

import (
	"context"
	"strings"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type ChatSearchResult struct {
	Messages []domain.MessageQuote `json:"messages"`
	Before   int64                 `json:"before_sequence,omitempty"`
}

func (s *Store) SearchChat(ctx context.Context, actor domain.User, conversationID, search string, before int64) (ChatSearchResult, error) {
	search = strings.TrimSpace(search)
	if !platform.ValidUUID(conversationID) || search == "" || len([]rune(search)) > 120 || strings.ContainsRune(search, 0) || before < 0 {
		return ChatSearchResult{}, apperr.ErrBadRequest
	}
	// The cursor advances through the conversation even if this bounded window contains no matches.
	return catalogJSON[ChatSearchResult](ctx, s.db, `
		with authorized as materialized (
			select c.id from conversations c where `+conversationListAccess+` and c.id=$4
		), history as materialized (
			select m.id,m.sequence,m.author_id,m.body from messages m join authorized c on c.id=m.conversation_id
			where m.organization_id=$1 and ($6::bigint=0 or m.sequence<$6)
			order by m.sequence desc limit 1001
		), scanned as (
			select * from history order by sequence desc limit 1000
		), located as materialized (
			-- In a C-locale database lower() leaves Cyrillic uppercase unchanged.
			-- Keep original text for previews and compute the character position once.
			select s.*, strpos(
				translate(lower(s.body), letters.uppercase, letters.lowercase),
				translate(lower($5), letters.uppercase, letters.lowercase)
			) as hit_at
			from scanned s cross join (values
				('АБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ','абвгдеёжзийклмнопрстуфхцчшщъыьэюя')
			) as letters(uppercase,lowercase)
		), matches as materialized (
			select * from located where hit_at>0 order by sequence desc limit 21
		)
		select jsonb_build_object(
			'messages',coalesce((select jsonb_agg(jsonb_build_object('id',id,'sequence',sequence,'author_id',author_id,
				'body',substr(body,greatest(1,hit_at-48),160)) order by sequence desc)
				from (select * from matches order by sequence desc limit 20) m),'[]'::jsonb),
			'before_sequence',case when (select count(*)>20 from matches)
				then (select sequence from matches order by sequence desc offset 19 limit 1)
				when (select count(*)>1000 from history) then (select min(sequence) from scanned) end
		) from authorized
	`, actor.OrganizationID, string(actor.Role), actor.ID, conversationID, search, before)
}

func (s *Store) SetChatMuted(ctx context.Context, actor domain.User, conversationID string, muted bool) error {
	if !platform.ValidUUID(conversationID) {
		return apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := lockConversationRelation(ctx, tx, actor, conversationID); err != nil {
		return err
	}
	// Serialize the preference and message notification decision on the conversation row.
	if _, err := tx.Exec(ctx, `select id from conversations where id=$1 for update`, conversationID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		insert into chat_notification_preferences(conversation_id,user_id,muted) values ($1,$2,$3)
		on conflict (conversation_id,user_id) do update set muted=excluded.muted
	`, conversationID, actor.ID, muted)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func chatQuote(ctx context.Context, q catalogQuerier, conversationID, messageID string) (*domain.MessageQuote, error) {
	if messageID == "" {
		return nil, nil
	}
	var quote domain.MessageQuote
	err := q.QueryRow(ctx, `select id::text,sequence,author_id::text,left(body,160)
		from messages where conversation_id=$1 and id=$2`, conversationID, messageID).
		Scan(&quote.ID, &quote.Sequence, &quote.AuthorID, &quote.Body)
	if err != nil {
		return nil, catalogError(err)
	}
	return &quote, nil
}

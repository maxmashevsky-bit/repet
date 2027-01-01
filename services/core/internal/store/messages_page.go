package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/domain"
)

const messagesPageSize = 100

func (s *Store) ReadMessagesPage(ctx context.Context, actor domain.User, query domain.MessagesPageQuery) (domain.MessagesPageData, error) {
	var result domain.MessagesPageData
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)

	var activity *time.Time
	var afterID *string
	if query.After != nil {
		activity, afterID = &query.After.Activity, &query.After.ID
	}
	const page = `
		and ($4='' or $4='guardian' and c.guardian_id is not null or $4='student' and c.guardian_id is null)
		and ($5='' or strpos(lower(case when c.tutor_id=$3 then coalesce(guardian.display_name,student.display_name) else tutor.display_name end
			|| case when c.guardian_id is not null then ' '||student.display_name else '' end),lower($5))>0)
		and ($6::timestamptz is null or (coalesce(last.created_at,c.created_at),c.id)<($6,$7::uuid))
		order by coalesce(last.created_at,c.created_at) desc,c.id desc limit $8`
	conversations, err := readConversations(ctx, tx, actor, page, query.Kind, query.Search, activity, afterID, messagesPageSize+1)
	if err != nil {
		return result, err
	}
	if len(conversations) > messagesPageSize {
		conversations = conversations[:messagesPageSize]
		last := conversations[len(conversations)-1]
		at := last.CreatedAt
		if last.LastMessageAt != nil {
			at = *last.LastMessageAt
		}
		result.NextCursor = fmt.Sprintf("%s/%s", at.UTC().Format(time.RFC3339Nano), last.ID)
	}
	result.Conversations = conversations
	if query.ConversationID != "" {
		items, err := readConversations(ctx, tx, actor, "and c.id=$4", query.ConversationID)
		if err != nil {
			return result, err
		}
		if len(items) > 0 {
			result.Selected = &items[0]
			if query.IncludeHistory {
				thread, err := listConversationMessages(ctx, tx, actor, query.ConversationID, MessagePageQuery{})
				if err != nil {
					return result, err
				}
				result.Thread = &thread
			}
		}
	}
	return result, tx.Commit(ctx)
}

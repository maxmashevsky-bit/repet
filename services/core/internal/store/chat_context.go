package store

import (
	"context"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type ChatContext struct {
	Lesson     *ChatContextLesson     `json:"lesson,omitempty"`
	Assignment *ChatContextAssignment `json:"assignment,omitempty"`
	Files      []domain.ChatFile      `json:"files"`
	HasMore    bool                   `json:"has_more"`
	Before     int64                  `json:"before_sequence,omitempty"`
}

type ChatContextLesson struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

type ChatContextAssignment struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	Title  string    `json:"title"`
	Status string    `json:"status"`
	DueAt  time.Time `json:"due_at"`
}

func (s *Store) ChatContext(ctx context.Context, actor domain.User, conversationID string, before int64) (ChatContext, error) {
	if !platform.ValidUUID(conversationID) || before < 0 {
		return ChatContext{}, apperr.ErrBadRequest
	}
	// The grant and each resource are evaluated in the same statement snapshot.
	return catalogJSON[ChatContext](ctx, s.db, `
		with authorized as materialized (
			select c.id,c.organization_id,c.tutor_id,r.student_id,r.id as relation_id,c.guardian_id
			from conversations c join relations r on `+conversationTeachingRelation+`
			where `+conversationListAccess+` and c.id=$4
		), file_page as materialized (
			select m.sequence,f.id,f.filename,f.content_type,f.size_bytes
			from authorized c join messages m on m.conversation_id=c.id and m.organization_id=c.organization_id
			join chat_files f on f.id=m.file_id and f.conversation_id=c.id and f.organization_id=c.organization_id
			where f.attached_at is not null and ($5::bigint=0 or m.sequence<$5)
			order by m.sequence desc limit 21
		)
		select jsonb_build_object(
			'lesson',(select jsonb_build_object('id',l.id,'title',l.title,'starts_at',l.starts_at,'ends_at',l.ends_at)
				from lessons l where l.organization_id=c.organization_id and l.relation_id=c.relation_id
				and l.tutor_id=c.tutor_id and l.student_id=c.student_id and l.status='scheduled' and l.starts_at>=now()
				order by l.starts_at,l.id limit 1),
			'assignment',(select jsonb_build_object('id',a.id,'kind',a.kind,'title',a.title,'status',a.status,'due_at',a.due_at)
				from assignments a where a.organization_id=c.organization_id and a.tutor_id=c.tutor_id and a.student_id=c.student_id
				and c.guardian_id is null and a.status in ('assigned','overdue','revision','submitted','done') and chat_reference_available(c.id,a.id,null)
				order by (a.status='done'),a.created_at desc,a.id limit 1),
			'files',coalesce((select jsonb_agg(to_jsonb(f)-'sequence' order by f.sequence desc)
				from (select * from file_page order by sequence desc limit 20) f),'[]'::jsonb),
			'has_more',(select count(*)>20 from file_page),
			'before_sequence',(select sequence from file_page order by sequence desc offset 19 limit 1)
		) from authorized c
	`, actor.OrganizationID, string(actor.Role), actor.ID, conversationID, before)
}

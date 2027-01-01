package store

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func (s *Store) UpdateProfile(ctx context.Context, actor domain.User, displayName, timezone, locale string) (domain.User, error) {
	displayName = strings.TrimSpace(displayName)
	timezone = strings.TrimSpace(timezone)
	locale = strings.TrimSpace(locale)
	if displayName == "" || len(displayName) > 120 || timezone == "" || len(timezone) > 100 || (locale != "ru" && locale != "en") {
		return domain.User{}, apperr.ErrBadRequest
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return domain.User{}, apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.User{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `
		update users set display_name=$1, timezone=$2, locale=$3, updated_at=now()
		where id=$4 and organization_id=$5
	`, displayName, timezone, locale, actor.ID, actor.OrganizationID); err != nil {
		return domain.User{}, err
	}
	if err := insertAudit(ctx, tx, actor, "profile.updated", "user", actor.ID, nil); err != nil {
		return domain.User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, err
	}
	return s.GetUser(ctx, actor.ID)
}

type rowsQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

const conversationListFrom = `from conversations c
	join users tutor on tutor.id=c.tutor_id
	left join relations chat_relation on chat_relation.id=c.relation_id and c.guardian_id is not null
	join users student on student.id=coalesce(c.student_id,chat_relation.student_id)
	left join users guardian on guardian.id=c.guardian_id`
const conversationListAccess = `c.organization_id=$1 and $2 in ('tutor','student','admin')
	and $3 in(c.tutor_id,coalesce(c.guardian_id,c.student_id))
	and active_chat_participant(c.id,c.organization_id,$3)`
const conversationListOrder = `order by coalesce(last.created_at,c.created_at) desc,c.id desc limit 100`
const conversationLastMessage = `left join lateral (
	select m.created_at,m.body,m.file_id,m.assignment_id from messages m
	where m.conversation_id=c.id order by m.sequence desc limit 1
) last on true`

func (s *Store) ListConversations(ctx context.Context, actor domain.User) ([]domain.Conversation, error) {
	return listConversations(ctx, s.db, actor)
}

func listConversations(ctx context.Context, q rowsQuerier, actor domain.User) ([]domain.Conversation, error) {
	return readConversations(ctx, q, actor, conversationListOrder)
}

func readConversations(ctx context.Context, q rowsQuerier, actor domain.User, suffix string, args ...any) ([]domain.Conversation, error) {
	return queryConversations(ctx, q, `
		select c.id::text, c.tutor_id::text, tutor.display_name, student.id::text, student.display_name,
		  coalesce(c.guardian_chat_grant_id::text,''),coalesce(c.guardian_id::text,''),coalesce(guardian.display_name,''),coalesce(c.relation_id::text,''),
		  case when last.body is null then '' when last.body<>'' then last.body when last.file_id is not null then 'Файл'
		       when last.assignment_id is not null then 'Задание' else 'Учебный урок' end,
		  c.created_at,last.created_at,coalesce(pref.muted,false),
		  (select count(*) from messages m where m.conversation_id=c.id and m.author_id<>$3 and m.sequence>coalesce((select last_sequence from message_read_cursors where conversation_id=c.id and user_id=$3),0))
		`+conversationListFrom+` `+conversationLastMessage+`
		left join chat_notification_preferences pref on pref.conversation_id=c.id and pref.user_id=$3
		where `+conversationListAccess+` `+suffix, append([]any{actor.OrganizationID, string(actor.Role), actor.ID}, args...)...)
}

func queryConversations(ctx context.Context, q rowsQuerier, statement string, args ...any) ([]domain.Conversation, error) {
	rows, err := q.Query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Conversation, 0)
	for rows.Next() {
		var item domain.Conversation
		if err := rows.Scan(&item.ID, &item.TutorID, &item.TutorName, &item.StudentID, &item.StudentName, &item.GuardianGrantID, &item.GuardianID, &item.GuardianName, &item.RelationID, &item.LastMessage, &item.CreatedAt, &item.LastMessageAt, &item.Muted, &item.UnreadCount); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) DashboardRosterUpdates(ctx context.Context, actor domain.User, knownVersion string) (domain.RosterUpdates, error) {
	var out domain.RosterUpdates
	if actor.Role != domain.RoleTutor {
		return out, apperr.ErrForbidden
	}
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	out.Version, err = conversationVersion(ctx, tx, actor, true)
	if err != nil {
		return out, err
	}
	if out.Version != knownVersion {
		relations, err := listRelations(ctx, tx, actor)
		if err != nil {
			return out, err
		}
		conversations, err := listConversations(ctx, tx, actor)
		if err != nil {
			return out, err
		}
		out.Relations = &relations
		out.Conversations = &conversations
	}
	return out, tx.Commit(ctx)
}

// Sequences and cursors track changes without reading message bodies or counting unread rows.
func conversationVersion(ctx context.Context, q catalogQuerier, actor domain.User, includeRelations bool) (string, error) {
	var version string
	err := q.QueryRow(ctx, `with visible_conversations as (
		select c.id,c.created_at,c.tutor_id,student.id as student_id,tutor.display_name as tutor_name,student.display_name as student_name,
			c.last_message_sequence,rc.last_sequence,last.created_at as last_message_at,pref.muted,guardian.display_name as guardian_name
		`+conversationListFrom+` `+conversationLastMessage+`
		left join message_read_cursors rc on rc.conversation_id=c.id and rc.user_id=$3
		left join chat_notification_preferences pref on pref.conversation_id=c.id and pref.user_id=$3
		where `+conversationListAccess+` `+conversationListOrder+`
	)
	select md5(jsonb_build_array(
		case when $4 then (select jsonb_agg(jsonb_build_array(r.id,r.tutor_id,r.student_id,r.status,r.created_at) order by r.id)
			from relations r where `+relationListAccess+`) end,
		(select jsonb_agg(to_jsonb(c) order by c.id) from visible_conversations c)
	)::text)`, actor.OrganizationID, string(actor.Role), actor.ID, includeRelations).Scan(&version)
	return version, err
}

func (s *Store) ChatUpdates(ctx context.Context, actor domain.User, knownVersion, conversationID string, page MessagePageQuery) (domain.ChatUpdates, error) {
	var out domain.ChatUpdates
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if conversationID != "" {
		thread, err := listConversationMessages(ctx, tx, actor, conversationID, page)
		if err != nil && !errors.Is(err, apperr.ErrNotFound) {
			return out, err
		}
		// An unavailable thread must not prevent the browser from receiving the new list.
		if err == nil {
			out.Thread = &thread
		}
	}
	out.ListVersion, err = conversationVersion(ctx, tx, actor, false)
	if err != nil {
		return out, err
	}
	if out.ListVersion != knownVersion {
		conversations, err := listConversations(ctx, tx, actor)
		if err != nil {
			return out, err
		}
		out.Conversations = &conversations
	}
	out.NotificationSummary, err = notificationSummary(ctx, tx, actor)
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

type MessagePageQuery struct {
	Offset          int
	AfterSequence   *int64
	BeforeSequence  *int64
	ThroughSequence *int64
}

func (s *Store) ListConversationMessages(ctx context.Context, actor domain.User, conversationID string, page MessagePageQuery) (domain.ConversationMessages, error) {
	return listConversationMessages(ctx, s.db, actor, conversationID, page)
}

func listConversationMessages(ctx context.Context, q interface {
	rowsQuerier
	catalogQuerier
}, actor domain.User, conversationID string, page MessagePageQuery) (domain.ConversationMessages, error) {
	var out domain.ConversationMessages
	if !platform.ValidUUID(conversationID) || page.Offset < 0 || page.Offset > 100000 {
		return out, apperr.ErrBadRequest
	}
	if err := authorizeConversation(ctx, q, actor, conversationID); err != nil {
		return out, err
	}
	order, sequenceFilter := "desc", ""
	args := []any{actor.OrganizationID, conversationID, page.Offset, actor.ID, page.AfterSequence}
	if page.AfterSequence != nil {
		order, sequenceFilter = "asc", " and m.sequence>$5::bigint"
	} else if page.BeforeSequence != nil {
		sequenceFilter = " and m.sequence<$6::bigint"
		args = append(args, *page.BeforeSequence)
	} else if page.ThroughSequence != nil {
		sequenceFilter = " and m.sequence<=$6::bigint"
		args = append(args, *page.ThroughSequence)
	}
	// The peer cursor is only visible inside this authorized conversation.
	if err := q.QueryRow(ctx, `select coalesce(max(rc.last_sequence),0)
		from conversations c join message_read_cursors rc on rc.conversation_id=c.id
		where `+conversationListAccess+` and c.id=$4 and rc.user_id<>$3`,
		actor.OrganizationID, string(actor.Role), actor.ID, conversationID).Scan(&out.PeerReadSequence); err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `
		with authorized as materialized (
			select c.id from conversations c
			where c.id=$2 and c.organization_id=$1 and active_chat_participant(c.id,c.organization_id,$4)
		), messages_page as materialized (
			select m.id,m.conversation_id,m.author_id,m.body,m.created_at,m.sequence,
			       m.file_id,m.assignment_id,m.learning_lesson_id,m.homework_attempt,m.reply_to_id,false as reference_only
			from messages m
			where m.organization_id=$1 and m.conversation_id=$2 and exists(select 1 from authorized)`+sequenceFilter+`
			order by m.sequence `+order+`
			limit 80 offset $3
		), recent_references as (
			select id,conversation_id,author_id,'' as body,created_at,sequence,file_id,
			       assignment_id,learning_lesson_id,homework_attempt,null::uuid as reply_to_id,true as reference_only
			from (
				select m.id,m.conversation_id,m.author_id,m.created_at,m.sequence,
				       m.file_id,m.assignment_id,m.learning_lesson_id,m.homework_attempt
				from messages m
				where $5::bigint is not null and m.organization_id=$1 and m.conversation_id=$2
				  and exists(select 1 from authorized)
				order by m.sequence desc limit 80
			) recent
			where sequence<=$5 and (assignment_id is not null or learning_lesson_id is not null)
		), page as (
			select * from messages_page
			union all select * from recent_references
		), attachments as materialized (
			select p.*, case
				when p.file_id is not null then 'file'
				when p.assignment_id is not null then 'assignment'
				when p.learning_lesson_id is not null then 'lesson'
				else ''
			end as kind,
			case when p.assignment_id is not null or p.learning_lesson_id is not null
				then chat_reference_available(p.conversation_id,p.assignment_id,p.learning_lesson_id)
				else false
			end as reference_available
			from page p
		)
		select p.id::text, p.conversation_id::text, p.author_id::text, p.body, p.created_at, p.sequence, p.reference_only, p.kind,
		       coalesce(f.id::text,a.id::text,l.id::text,''),
		       coalesce(f.filename,a.title,v.title,''), coalesce(f.content_type,''), coalesce(f.size_bytes,0), case when p.reference_available then coalesce(p.homework_attempt,0) else 0 end,
		       coalesce(reply.id::text,''),coalesce(reply.sequence,0),coalesce(reply.author_id::text,''),coalesce(left(reply.body,160),'')
		from attachments p
		left join chat_files f on f.id=p.file_id and f.conversation_id=p.conversation_id and f.attached_at is not null
		left join assignments a on a.id=p.assignment_id and p.reference_available
		left join learning_lessons l on l.id=p.learning_lesson_id and p.reference_available
		left join lesson_versions v on v.id=l.published_version_id
		left join messages reply on reply.conversation_id=p.conversation_id and reply.id=p.reply_to_id
		order by p.sequence
	`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	out.Messages = make([]domain.Message, 0)
	for rows.Next() {
		var msg domain.Message
		var attachment domain.ChatAttachment
		var referenceOnly bool
		var quote domain.MessageQuote
		var contentType string
		var size int64
		if err := rows.Scan(&msg.ID, &msg.ConversationID, &msg.AuthorID, &msg.Body, &msg.CreatedAt, &msg.Sequence, &referenceOnly,
			&attachment.Kind, &attachment.ID, &attachment.Title, &contentType, &size, &attachment.HomeworkAttempt, &quote.ID, &quote.Sequence, &quote.AuthorID, &quote.Body); err != nil {
			return out, err
		}
		if attachment.Kind != "" {
			attachment.Available = attachment.ID != ""
			if attachment.Kind == "file" {
				if !attachment.Available {
					return out, apperr.ErrNotFound
				}
				attachment.File = &domain.ChatFile{ID: attachment.ID, Filename: attachment.Title, ContentType: contentType, Size: size}
			}
			msg.Attachment = &attachment
		}
		if quote.ID != "" {
			msg.Reply = &quote
		}
		if referenceOnly {
			out.References = append(out.References, domain.MessageReferenceUpdate{ID: msg.ID, Attachment: msg.Attachment})
		} else {
			out.Messages = append(out.Messages, msg)
		}
	}
	return out, rows.Err()
}

func (s *Store) SendMessage(ctx context.Context, actor domain.User, conversationID, body, idempotencyKey string) (domain.Message, error) {
	return s.SendChatMessage(ctx, actor, conversationID, domain.MessageInput{Body: body}, idempotencyKey)
}

func (s *Store) SendChatMessage(ctx context.Context, actor domain.User, conversationID string, in domain.MessageInput, idempotencyKey string) (domain.Message, error) {
	body := strings.TrimSpace(in.Body)
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	attachments := 0
	for _, id := range []string{in.FileID, in.AssignmentID, in.LessonID} {
		if id != "" {
			attachments++
			if !platform.ValidUUID(id) {
				return domain.Message{}, apperr.ErrBadRequest
			}
		}
	}
	if !platform.ValidUUID(conversationID) || (in.ReplyToID != "" && !platform.ValidUUID(in.ReplyToID)) || (body == "" && attachments == 0) || attachments > 1 || len([]rune(body)) > 4000 || idempotencyKey == "" || len(idempotencyKey) > 120 {
		return domain.Message{}, apperr.ErrBadRequest
	}
	if err := s.authorizeConversation(ctx, actor, conversationID); err != nil {
		return domain.Message{}, err
	}
	id, err := platform.NewUUID()
	if err != nil {
		return domain.Message{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.Message{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,1522))`, conversationID+actor.ID+idempotencyKey); err != nil {
		return domain.Message{}, err
	}
	recipientID, err := lockConversationRelation(ctx, tx, actor, conversationID)
	if err != nil {
		return domain.Message{}, err
	}
	var msg domain.Message
	var fileID, assignmentID, lessonID, replyID string
	err = tx.QueryRow(ctx, `select id::text,conversation_id::text,author_id::text,body,created_at,sequence,coalesce(file_id::text,''),coalesce(assignment_id::text,''),coalesce(learning_lesson_id::text,''),coalesce(reply_to_id::text,'') from messages where conversation_id=$1 and author_id=$2 and idempotency_key=$3`, conversationID, actor.ID, idempotencyKey).Scan(&msg.ID, &msg.ConversationID, &msg.AuthorID, &msg.Body, &msg.CreatedAt, &msg.Sequence, &fileID, &assignmentID, &lessonID, &replyID)
	if err == nil {
		if msg.Body != body || fileID != in.FileID || assignmentID != in.AssignmentID || lessonID != in.LessonID || replyID != in.ReplyToID {
			return domain.Message{}, apperr.ErrConflict
		}
		msg.Attachment, err = s.chatAttachment(ctx, tx, conversationID, fileID, assignmentID, lessonID)
		if err != nil {
			return domain.Message{}, err
		}
		msg.Reply, err = chatQuote(ctx, tx, conversationID, replyID)
		if err != nil {
			return domain.Message{}, err
		}
		return msg, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.Message{}, err
	}
	if in.FileID != "" {
		var found bool
		err = tx.QueryRow(ctx, `select true from chat_files where id=$1 and conversation_id=$2 and owner_id=$3 and organization_id=$4 and attached_at is null and expires_at>clock_timestamp() for update`, in.FileID, conversationID, actor.ID, actor.OrganizationID).Scan(&found)
		if err != nil {
			return domain.Message{}, catalogError(err)
		}
	}
	var available bool
	if err = tx.QueryRow(ctx, `select chat_reference_available($1,$2,$3)`, conversationID, nullableUUID(in.AssignmentID), nullableUUID(in.LessonID)).Scan(&available); err != nil {
		return domain.Message{}, err
	}
	if !available {
		return domain.Message{}, apperr.ErrNotFound
	}
	msg.Reply, err = chatQuote(ctx, tx, conversationID, in.ReplyToID)
	if err != nil {
		return domain.Message{}, err
	}
	err = tx.QueryRow(ctx, `
		insert into messages (id, organization_id, conversation_id, author_id, body, idempotency_key,file_id,assignment_id,learning_lesson_id,reply_to_id)
		values ($1, $2, $3, $4, $5, $6,$7,$8,$9,$10)
		returning id::text, conversation_id::text, author_id::text, body, created_at, sequence
	`, id, actor.OrganizationID, conversationID, actor.ID, body, idempotencyKey, nullableUUID(in.FileID), nullableUUID(in.AssignmentID), nullableUUID(in.LessonID), nullableUUID(in.ReplyToID)).Scan(&msg.ID, &msg.ConversationID, &msg.AuthorID, &msg.Body, &msg.CreatedAt, &msg.Sequence)
	if err != nil {
		return domain.Message{}, err
	}
	msg.Attachment, err = s.chatAttachment(ctx, tx, conversationID, in.FileID, in.AssignmentID, in.LessonID)
	if err != nil {
		return domain.Message{}, err
	}
	var muted bool
	if err := tx.QueryRow(ctx, `select coalesce((select muted from chat_notification_preferences
		where conversation_id=$1 and user_id=$2),false)`, conversationID, recipientID).Scan(&muted); err != nil {
		return domain.Message{}, err
	}
	if !muted {
		if _, err := tx.Exec(ctx, `insert into notifications
			(id,organization_id,user_id,title,body,href,idempotency_key,chat_conversation_id)
			values(gen_random_uuid(),$1,$2,'Новое сообщение','Новое сообщение в Репете',$3,$4,$5)
			on conflict (user_id,idempotency_key) do nothing`, actor.OrganizationID, recipientID,
			"/messages?conversation="+conversationID, "message:"+msg.ID, conversationID); err != nil {
			return domain.Message{}, err
		}
	}
	if err := insertAudit(ctx, tx, actor, "message.sent", "conversation", conversationID, nil); err != nil {
		return domain.Message{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Message{}, err
	}
	return msg, nil
}

func (s *Store) ListAssignments(ctx context.Context, actor domain.User) ([]domain.Assignment, error) {
	page, err := s.searchAssignments(ctx, actor, 0, "", "", true)
	return page.Assignments, err
}

const assignmentVisibleToStudent = `a.status<>'draft'`
const assignmentListAccess = `a.organization_id=$1 and ($2='admin' or a.tutor_id=$3 or a.student_id=$3)
	and ($2<>'student' or ` + assignmentVisibleToStudent + `)
	and ((a.kind='text' and not exists(select 1 from html_assignment_links h where h.assignment_id=a.id))
		or ($2 in ('tutor','student') and ` + assignmentHasActiveRelation + `))`

func (s *Store) DashboardAssignments(ctx context.Context, actor domain.User) (domain.DashboardAssignments, error) {
	if !actor.Role.Valid() || !platform.ValidUUID(actor.ID) || !platform.ValidUUID(actor.OrganizationID) {
		return domain.DashboardAssignments{}, apperr.ErrForbidden
	}
	return catalogJSON[domain.DashboardAssignments](ctx, s.db, `with visible as materialized (
		select a.id,a.student_id,a.title,a.topic,a.status,a.due_at,a.max_score,a.kind from assignments a
		where `+assignmentListAccess+` and
			(($2<>'tutor' and a.status='done') or (`+assignmentHasActiveRelation+` and
				(($2='tutor' and a.status='submitted') or ($2<>'tutor' and a.status in ('assigned','revision')))))
	), to_review as (
		select id,student_id,title,status,due_at from visible where status='submitted' order by due_at,id limit 3
	)
	select jsonb_build_object(
		'review_total',(select count(*) from visible where status='submitted'),
		'review',coalesce((select jsonb_agg(jsonb_build_object('id',r.id,'title',r.title,'status',r.status,'due_at',r.due_at,
			'student_name',u.display_name) order by r.due_at,r.id) from to_review r join users u on u.id=r.student_id),'[]'::jsonb),
		'open',(select jsonb_build_object('id',v.id,'title',v.title,'topic',v.topic,'status',v.status,'due_at',v.due_at,
			'started',v.kind='material' and exists(select 1 from learning_attempts la where la.assignment_id=v.id))
			from visible v where status in ('assigned','revision') order by due_at,id limit 1),
		'checked',(select jsonb_build_object('id',v.id,'title',v.title,'status',v.status,'due_at',v.due_at,
			'score',sub.score,'max_score',v.max_score) from visible v
			left join assignment_submissions sub on sub.assignment_id=v.id and sub.student_id=v.student_id
			where v.status='done' order by v.due_at,v.id limit 1)
	)`, actor.OrganizationID, string(actor.Role), actor.ID)
}

func (s *Store) ListAssignmentsPage(ctx context.Context, actor domain.User, offset int) ([]domain.Assignment, error) {
	page, err := s.SearchAssignments(ctx, actor, offset, "", "")
	return page.Assignments, err
}

type AssignmentPage struct {
	Assignments []domain.Assignment `json:"assignments"`
	HasMore     bool                `json:"has_more"`
	NextOffset  int                 `json:"next_offset"`
}

type AssignmentCardsPage struct {
	Assignments []domain.AssignmentCard `json:"assignments"`
	HasMore     bool                    `json:"has_more"`
	NextOffset  int                     `json:"next_offset"`
}

const assignmentPageSize = 100
const assignmentListFilter = assignmentListAccess + `
	and ($5='' or a.status=$5 or ($5='open' and a.status in ('assigned','revision','overdue'))
		or ($5='review' and a.status='submitted' and a.kind in ('text','file')))
	and ($6='' or strpos(lower(a.title),lower($6))>0)`

func validateAssignmentList(actor domain.User, offset int, filter, query string) error {
	switch filter {
	case "", "open", "assigned", "submitted", "review", "done":
	default:
		return apperr.ErrBadRequest
	}
	if offset < 0 || offset > 100000 || len(query) > 400 || strings.ContainsRune(query, 0) {
		return apperr.ErrBadRequest
	}
	if !actor.Role.Valid() || !platform.ValidUUID(actor.ID) || !platform.ValidUUID(actor.OrganizationID) {
		return apperr.ErrForbidden
	}
	return nil
}

func (s *Store) SearchAssignmentCards(ctx context.Context, actor domain.User, offset int, filter, query string) (AssignmentCardsPage, error) {
	query = strings.TrimSpace(query)
	if err := validateAssignmentList(actor, offset, filter, query); err != nil {
		return AssignmentCardsPage{}, err
	}
	rows, err := s.db.Query(ctx, `with page as (
		select a.id,a.kind,a.title,a.student_id,a.topic,a.status,a.due_at from assignments a
		where `+assignmentListFilter+` order by a.due_at,a.id limit $7 offset $4
	)
	select p.id::text,p.kind,p.title,u.display_name,p.topic,p.status,p.due_at,coalesce(sub.submission_revision,0),
		exists(select 1 from html_assignment_links h where h.assignment_id=p.id)
	from page p join users u on u.id=p.student_id
	left join assignment_submissions sub on sub.assignment_id=p.id and sub.student_id=p.student_id
	order by p.due_at,p.id`, actor.OrganizationID, string(actor.Role), actor.ID, offset, filter, query, assignmentPageSize+1)
	if err != nil {
		return AssignmentCardsPage{}, err
	}
	defer rows.Close()
	page := AssignmentCardsPage{Assignments: make([]domain.AssignmentCard, 0, assignmentPageSize)}
	for rows.Next() {
		if len(page.Assignments) == assignmentPageSize {
			page.HasMore = offset+assignmentPageSize <= 100000
			break
		}
		var card domain.AssignmentCard
		if err := rows.Scan(&card.ID, &card.Kind, &card.Title, &card.StudentName, &card.Topic, &card.Status, &card.DueAt, &card.SubmissionRevision, &card.HasHTML); err != nil {
			return AssignmentCardsPage{}, err
		}
		page.Assignments = append(page.Assignments, card)
	}
	page.NextOffset = offset + len(page.Assignments)
	return page, rows.Err()
}

func (s *Store) SearchAssignments(ctx context.Context, actor domain.User, offset int, filter, query string) (AssignmentPage, error) {
	return s.searchAssignments(ctx, actor, offset, filter, query, false)
}

func (s *Store) searchAssignments(ctx context.Context, actor domain.User, offset int, filter, query string, dashboard bool) (AssignmentPage, error) {
	const size = assignmentPageSize
	query = strings.TrimSpace(query)
	if err := validateAssignmentList(actor, offset, filter, query); err != nil {
		return AssignmentPage{}, err
	}
	rows, err := s.db.Query(ctx, `
		select a.id::text, a.tutor_id::text, a.student_id::text, student.display_name, a.title, a.subject, a.topic, a.body,
		  a.status, a.due_at, a.max_score, sub.score, coalesce(sub.feedback, ''), coalesce(sub.answer, ''), coalesce(sub.submission_revision, 0), a.created_at,a.kind,`+assignmentMaterialJSON+`,`+assignmentHTMLJSON+`,not `+assignmentHasActiveRelation+`
		from assignments a
		join users student on student.id=a.student_id
		left join assignment_submissions sub on sub.assignment_id=a.id and sub.student_id=a.student_id
		left join material_assignments ma on ma.assignment_id=a.id
		where `+assignmentListFilter+`
		order by case when $8 and (($2='student' and a.status in ('assigned','revision')) or ($2='tutor' and a.status='submitted')) then 0 else 1 end,
		  a.due_at asc, a.id asc
		limit $7
		offset $4
	`, actor.OrganizationID, string(actor.Role), actor.ID, offset, filter, query, size+1, dashboard)
	if err != nil {
		return AssignmentPage{}, err
	}
	defer rows.Close()
	out := AssignmentPage{Assignments: make([]domain.Assignment, 0, size)}
	for rows.Next() {
		if len(out.Assignments) == size {
			out.HasMore = offset+size <= 100000
			break
		}
		var item domain.Assignment
		if err := rows.Scan(&item.ID, &item.TutorID, &item.StudentID, &item.StudentName, &item.Title, &item.Subject, &item.Topic, &item.Body, &item.Status, &item.DueAt, &item.MaxScore, &item.Score, &item.Feedback, &item.Answer, &item.SubmissionRevision, &item.CreatedAt, &item.Kind, &item.Material, &item.HTML, &item.ReadOnly); err != nil {
			return AssignmentPage{}, err
		}
		out.Assignments = append(out.Assignments, item)
	}
	out.NextOffset = offset + len(out.Assignments)
	return out, rows.Err()
}

func (s *Store) CreateAssignment(ctx context.Context, actor domain.User, studentID, title, subject, topic, body string, dueAt time.Time, maxScore int, files ...AssignmentFileInput) (domain.Assignment, error) {
	return s.CreateLessonAssignment(ctx, actor, "", studentID, title, subject, topic, body, dueAt, maxScore, files...)
}

func (s *Store) CreateLessonAssignment(ctx context.Context, actor domain.User, lessonID, studentID, title, subject, topic, body string, dueAt time.Time, maxScore int, files ...AssignmentFileInput) (domain.Assignment, error) {
	if lessonID != "" && (!platform.ValidUUID(lessonID) || actor.Role != domain.RoleTutor) {
		return domain.Assignment{}, apperr.ErrBadRequest
	}
	if actor.Role != domain.RoleTutor && actor.Role != domain.RoleAdmin {
		return domain.Assignment{}, apperr.ErrForbidden
	}
	if !platform.ValidUUID(studentID) || strings.TrimSpace(title) == "" || len(title) > 180 || (strings.TrimSpace(body) == "" && len(files) == 0) || len(body) > 4000 || len(subject) > 80 || len(topic) > 120 || !dueAt.After(time.Now()) || maxScore < 1 || maxScore > 1000 {
		return domain.Assignment{}, apperr.ErrBadRequest
	}
	if len(files) > 0 {
		if _, err := s.GetRelationByParticipants(ctx, actor, actor.ID, studentID); err != nil {
			return domain.Assignment{}, err
		}
	}
	normalizedFiles, metadata, err := s.prepareAssignmentFiles(ctx, files)
	if err != nil {
		return domain.Assignment{}, err
	}
	id, err := platform.NewUUID()
	if err != nil {
		return domain.Assignment{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.Assignment{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockActiveTeachingRelation(ctx, tx, actor.OrganizationID, actor.ID, studentID); err != nil {
		return domain.Assignment{}, err
	}
	if lessonID != "" {
		if err := markLessonHomeworkIssued(ctx, tx, actor, lessonID, studentID); err != nil {
			return domain.Assignment{}, err
		}
	}
	var item domain.Assignment
	err = tx.QueryRow(ctx, `
		insert into assignments (id, organization_id, tutor_id, student_id, title, subject, topic, body, status, due_at, max_score,source_lesson_id)
		values ($1, $2, $3, $4, $5, $6, $7, $8, 'assigned', $9, $10,nullif($11::text,'')::uuid)
		returning id::text, tutor_id::text, student_id::text, title, subject, topic, body, status, due_at, max_score, created_at
	`, id, actor.OrganizationID, actor.ID, studentID, limit(title, 180), limit(subject, 80), limit(topic, 120), limit(body, 4000), dueAt, maxScore, lessonID).Scan(&item.ID, &item.TutorID, &item.StudentID, &item.Title, &item.Subject, &item.Topic, &item.Body, &item.Status, &item.DueAt, &item.MaxScore, &item.CreatedAt)
	if err != nil {
		return domain.Assignment{}, err
	}
	if err = insertAssignmentFiles(ctx, tx, id, "condition", normalizedFiles, metadata); err != nil {
		return domain.Assignment{}, catalogError(err)
	}
	if err := insertNotification(ctx, tx, actor.OrganizationID, studentID, "Новое задание", item.Title, "/tasks?task="+item.ID, "assignment:"+item.ID+":published"); err != nil {
		return domain.Assignment{}, err
	}
	if err := insertAudit(ctx, tx, actor, "assignment.published", "assignment", item.ID, nil); err != nil {
		return domain.Assignment{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Assignment{}, catalogError(err)
	}
	return s.getAssignmentForActor(ctx, actor, item.ID)
}

func markLessonHomeworkIssued(ctx context.Context, tx pgx.Tx, actor domain.User, lessonID, studentID string) error {
	tag, err := tx.Exec(ctx, `update lessons set homework_sent_at=clock_timestamp(),homework_due_at=null,workflow_revision=workflow_revision+1 where id=$1 and organization_id=$2 and tutor_id=$3 and student_id=$4 and status='completed' and actual_finished_at is not null and homework_sent_at is null and not homework_skipped and exists(select from relations r where r.id=lessons.relation_id and r.status='active')`, lessonID, actor.OrganizationID, actor.ID, studentID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return apperr.ErrConflict
	}
	return nil
}

func (s *Store) SubmitAssignment(ctx context.Context, actor domain.User, assignmentID, answer string) (domain.Assignment, error) {
	return s.submitAssignment(ctx, actor, assignmentID, answer, nil)
}

// SubmitAssignmentAtRevision is required for callers submitting from an assignment snapshot.
func (s *Store) SubmitAssignmentAtRevision(ctx context.Context, actor domain.User, assignmentID, answer string, expectedSubmissionRevision int64, files ...AssignmentFileInput) (domain.Assignment, error) {
	if expectedSubmissionRevision < 0 {
		return domain.Assignment{}, apperr.ErrBadRequest
	}
	return s.submitAssignment(ctx, actor, assignmentID, answer, &expectedSubmissionRevision, files...)
}

func (s *Store) submitAssignment(ctx context.Context, actor domain.User, assignmentID, answer string, expectedSubmissionRevision *int64, files ...AssignmentFileInput) (domain.Assignment, error) {
	if actor.Role != domain.RoleStudent {
		return domain.Assignment{}, apperr.ErrForbidden
	}
	answer = strings.TrimSpace(answer)
	if !platform.ValidUUID(assignmentID) || len(answer) > 8000 {
		return domain.Assignment{}, apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.Assignment{}, err
	}
	defer tx.Rollback(ctx)
	var tutorID, title, status string
	err = tx.QueryRow(ctx, `select a.tutor_id::text, a.title, a.status from assignments a
		join relations rel on `+assignmentTeachingRelation+`
		where a.id=$1 and a.organization_id=$2 and a.student_id=$3 and a.kind='text' and `+assignmentVisibleToStudent+`
		for update of a for share of rel`, assignmentID, actor.OrganizationID, actor.ID).Scan(&tutorID, &title, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Assignment{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Assignment{}, err
	}
	if expectedSubmissionRevision != nil {
		// Read after acquiring the assignment lock so this sees any submission committed while waiting.
		var currentRevision int64
		err = tx.QueryRow(ctx, `select submission_revision from assignment_submissions
			where assignment_id=$1 and organization_id=$2 and student_id=$3`, assignmentID, actor.OrganizationID, actor.ID).Scan(&currentRevision)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return domain.Assignment{}, err
		}
		if currentRevision != *expectedSubmissionRevision {
			return domain.Assignment{}, apperr.ErrConflict
		}
	}
	if status != "assigned" && status != "revision" {
		return domain.Assignment{}, apperr.ErrInvalidState
	}
	if answer == "" && len(files) == 0 {
		var hasFiles bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from assignment_files where assignment_id=$1 and purpose='submission')`, assignmentID).Scan(&hasFiles); err != nil {
			return domain.Assignment{}, err
		}
		if !hasFiles {
			return domain.Assignment{}, apperr.ErrBadRequest
		}
	}
	normalizedFiles, metadata, err := s.prepareAssignmentFiles(ctx, files)
	if err != nil {
		return domain.Assignment{}, err
	}
	if len(files) > 0 {
		if _, err = tx.Exec(ctx, `delete from assignment_files where assignment_id=$1 and purpose='submission'`, assignmentID); err != nil {
			return domain.Assignment{}, err
		}
		if err = insertAssignmentFiles(ctx, tx, assignmentID, "submission", normalizedFiles, metadata); err != nil {
			return domain.Assignment{}, catalogError(err)
		}
	}
	subID, err := platform.NewUUID()
	if err != nil {
		return domain.Assignment{}, err
	}
	var submittedAt time.Time
	err = tx.QueryRow(ctx, `
		insert into assignment_submissions (id, organization_id, assignment_id, student_id, answer)
		values ($1, $2, $3, $4, $5)
		on conflict (assignment_id, student_id) do update set answer=excluded.answer, submitted_at=now(), score=null, feedback='', graded_at=null,
		  submission_revision=assignment_submissions.submission_revision+1
		returning submitted_at
	`, subID, actor.OrganizationID, assignmentID, actor.ID, answer).Scan(&submittedAt)
	if err != nil {
		return domain.Assignment{}, err
	}
	_, err = tx.Exec(ctx, `update assignments set status='submitted' where id=$1 and organization_id=$2`, assignmentID, actor.OrganizationID)
	if err != nil {
		return domain.Assignment{}, err
	}
	if err := insertNotification(ctx, tx, actor.OrganizationID, tutorID, "Работа отправлена", title, "/tasks?task="+assignmentID, "assignment:"+assignmentID+":submitted:"+submittedAt.Format(time.RFC3339Nano)); err != nil {
		return domain.Assignment{}, err
	}
	if err := insertAudit(ctx, tx, actor, "assignment.submitted", "assignment", assignmentID, nil); err != nil {
		return domain.Assignment{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Assignment{}, catalogError(err)
	}
	return s.getAssignmentForActor(ctx, actor, assignmentID)
}

func (s *Store) GradeAssignment(ctx context.Context, actor domain.User, assignmentID string, score int, feedback string, revision bool) (domain.Assignment, error) {
	return s.gradeAssignment(ctx, actor, assignmentID, score, feedback, revision, 0)
}

// GradeAssignmentAtRevision is mandatory for callers grading a previously read answer.
func (s *Store) GradeAssignmentAtRevision(ctx context.Context, actor domain.User, assignmentID string, score int, feedback string, revision bool, expectedSubmissionRevision int64) (domain.Assignment, error) {
	if expectedSubmissionRevision <= 0 {
		return domain.Assignment{}, apperr.ErrBadRequest
	}
	return s.gradeAssignment(ctx, actor, assignmentID, score, feedback, revision, expectedSubmissionRevision)
}

func (s *Store) gradeAssignment(ctx context.Context, actor domain.User, assignmentID string, score int, feedback string, revision bool, expectedSubmissionRevision int64) (domain.Assignment, error) {
	if actor.Role != domain.RoleTutor && actor.Role != domain.RoleAdmin {
		return domain.Assignment{}, apperr.ErrForbidden
	}
	if !platform.ValidUUID(assignmentID) || len(feedback) > 4000 {
		return domain.Assignment{}, apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.Assignment{}, err
	}
	defer tx.Rollback(ctx)
	var studentID, title, currentStatus string
	var maxScore int
	err = tx.QueryRow(ctx, `select a.student_id::text, a.title, a.status, a.max_score from assignments a
		join relations rel on `+assignmentTeachingRelation+`
		where a.id=$1 and a.organization_id=$2 and a.kind='text'
		and (($3='tutor' and a.tutor_id=$4) or ($3='admin' and not exists(select 1 from html_assignment_links h where h.assignment_id=a.id)))
		for update of a for share of rel`, assignmentID, actor.OrganizationID, string(actor.Role), actor.ID).Scan(&studentID, &title, &currentStatus, &maxScore)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Assignment{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.Assignment{}, err
	}
	var submissionRevision int64
	err = tx.QueryRow(ctx, `select submission_revision from assignment_submissions
		where assignment_id=$1 and organization_id=$2 and student_id=$3 for update`, assignmentID, actor.OrganizationID, studentID).Scan(&submissionRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Assignment{}, apperr.ErrInvalidState
	}
	if err != nil {
		return domain.Assignment{}, err
	}
	if expectedSubmissionRevision > 0 && submissionRevision != expectedSubmissionRevision {
		return domain.Assignment{}, apperr.ErrConflict
	}
	if currentStatus != "submitted" {
		return domain.Assignment{}, apperr.ErrInvalidState
	}
	status := "done"
	action := "assignment.graded"
	if revision {
		status = "revision"
		action = "assignment.revision_requested"
	}
	if score < 0 || score > maxScore {
		return domain.Assignment{}, apperr.ErrBadRequest
	}
	tag, err := tx.Exec(ctx, `
		update assignment_submissions set score=$1, feedback=$2, graded_at=now()
		where assignment_id=$3 and organization_id=$4 and student_id=$5 and submission_revision=$6
	`, score, strings.TrimSpace(feedback), assignmentID, actor.OrganizationID, studentID, submissionRevision)
	if err != nil {
		return domain.Assignment{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.Assignment{}, apperr.ErrInvalidState
	}
	_, err = tx.Exec(ctx, `update assignments set status=$1 where id=$2 and organization_id=$3`, status, assignmentID, actor.OrganizationID)
	if err != nil {
		return domain.Assignment{}, err
	}
	if err := insertNotification(ctx, tx, actor.OrganizationID, studentID, "Проверка задания", title, "/tasks?task="+assignmentID, "assignment:"+assignmentID+":"+status+":"+time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return domain.Assignment{}, err
	}
	if err := insertAudit(ctx, tx, actor, action, "assignment", assignmentID, nil); err != nil {
		return domain.Assignment{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Assignment{}, err
	}
	return s.getAssignmentForActor(ctx, actor, assignmentID)
}

func (s *Store) ListNotifications(ctx context.Context, actor domain.User) ([]domain.Notification, error) {
	return s.ListNotificationsPage(ctx, actor, 0)
}

func (s *Store) NotificationSummary(ctx context.Context, actor domain.User) (domain.NotificationSummary, error) {
	return notificationSummary(ctx, s.db, actor)
}

const visibleNotification = `organization_id=$1 and user_id=$2
	and (chat_conversation_id is null or active_chat_participant(chat_conversation_id,organization_id,user_id))`

func notificationSummary(ctx context.Context, q catalogQuerier, actor domain.User) (domain.NotificationSummary, error) {
	var summary domain.NotificationSummary
	err := q.QueryRow(ctx, `select
		(select count(*) from notifications where `+visibleNotification+` and read_at is null),
		(select md5(coalesce(jsonb_agg(jsonb_build_array(id,read_at) order by created_at desc,id desc)::text,'[]'))
			from (select id,read_at,created_at from notifications
				where `+visibleNotification+` order by created_at desc,id desc limit 30) latest)
	`, actor.OrganizationID, actor.ID).Scan(&summary.Unread, &summary.Version)
	return summary, err
}

func (s *Store) ListNotificationsPage(ctx context.Context, actor domain.User, offset int) ([]domain.Notification, error) {
	if offset < 0 || offset > 100000 {
		return nil, apperr.ErrBadRequest
	}
	rows, err := s.db.Query(ctx, `
		select id::text, title, body, href, read_at, created_at
		from notifications
		where `+visibleNotification+`
		order by created_at desc, id desc
		limit 30
		offset $3
	`, actor.OrganizationID, actor.ID, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Notification, 0)
	for rows.Next() {
		var item domain.Notification
		if err := rows.Scan(&item.ID, &item.Title, &item.Body, &item.Href, &item.ReadAt, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func insertNotification(ctx context.Context, tx pgx.Tx, organizationID, userID, title, body, href, idempotencyKey string) error {
	id, err := platform.NewUUID()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		insert into notifications (id, organization_id, user_id, title, body, href, idempotency_key)
		values ($1, $2, $3, $4, $5, $6, $7)
		on conflict (user_id, idempotency_key) do nothing
	`, id, organizationID, userID, limit(title, 120), limit(body, 300), limit(href, 300), idempotencyKey)
	return err
}

func (s *Store) MarkNotificationRead(ctx context.Context, actor domain.User, notificationID string) error {
	if !platform.ValidUUID(notificationID) {
		return apperr.ErrBadRequest
	}
	tag, err := s.db.Exec(ctx, `update notifications set read_at=coalesce(read_at, now()) where `+visibleNotification+` and id=$3`, actor.OrganizationID, actor.ID, notificationID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.ErrNotFound
	}
	return nil
}

func (s *Store) MarkAllNotificationsRead(ctx context.Context, actor domain.User) error {
	_, err := s.db.Exec(ctx, `update notifications set read_at=now() where `+visibleNotification+` and read_at is null`, actor.OrganizationID, actor.ID)
	return err
}

func (s *Store) EndRelation(ctx context.Context, actor domain.User, relationID string) error {
	if actor.Role != domain.RoleTutor && actor.Role != domain.RoleStudent {
		return apperr.ErrForbidden
	}
	if !platform.ValidUUID(relationID) {
		return apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var status string
	err = tx.QueryRow(ctx, `select status from relations where id=$1 and organization_id=$2
		and (($3='tutor' and tutor_id=$4) or ($3='student' and student_id=$4)) for update`,
		relationID, actor.OrganizationID, string(actor.Role), actor.ID).Scan(&status)
	if err != nil {
		return catalogError(err)
	}
	if status == "ended" {
		return nil
	}
	if status != "active" {
		return apperr.ErrInvalidState
	}
	if _, err = tx.Exec(ctx, `update relations set status='ended',ended_at=clock_timestamp() where id=$1`, relationID); err != nil {
		return err
	}
	if err = insertAudit(ctx, tx, actor, "relation.ended", "relation", relationID, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const assignmentTeachingRelation = `rel.organization_id=a.organization_id
	and rel.tutor_id=a.tutor_id and rel.student_id=a.student_id and rel.status='active'`
const assignmentHasActiveRelation = `exists(select 1 from relations rel where ` + assignmentTeachingRelation + `)`

// Hold the relationship grant until the write commits. Ending the relationship takes an exclusive lock.
func lockActiveTeachingRelation(ctx context.Context, tx pgx.Tx, organizationID, tutorID, studentID string) error {
	var active bool
	err := tx.QueryRow(ctx, `select true from relations where organization_id=$1 and tutor_id=$2 and student_id=$3
		and status='active' for share`, organizationID, tutorID, studentID).Scan(&active)
	return catalogError(err)
}

func (s *Store) GetRelationByParticipants(ctx context.Context, actor domain.User, tutorID, studentID string) (domain.Relation, error) {
	if !platform.ValidUUID(tutorID) || !platform.ValidUUID(studentID) {
		return domain.Relation{}, apperr.ErrBadRequest
	}
	row := s.db.QueryRow(ctx, `
		select id::text, tutor_id::text, student_id::text, status, created_at
		from relations
		where organization_id=$1 and tutor_id=$2 and student_id=$3 and status='active' and ($4='admin' or tutor_id=$5 or student_id=$5)
	`, actor.OrganizationID, tutorID, studentID, string(actor.Role), actor.ID)
	var rel domain.Relation
	if err := row.Scan(&rel.ID, &rel.TutorID, &rel.StudentID, &rel.Status, &rel.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Relation{}, apperr.ErrNotFound
		}
		return domain.Relation{}, err
	}
	return rel, nil
}

func (s *Store) authorizeConversation(ctx context.Context, actor domain.User, conversationID string) error {
	return authorizeConversation(ctx, s.db, actor, conversationID)
}

const conversationTeachingRelation = `r.organization_id=c.organization_id and r.tutor_id=c.tutor_id and r.status='active'
	and ((c.guardian_chat_grant_id is null and r.student_id=c.student_id)
		or (c.guardian_chat_grant_id is not null and r.id=c.relation_id))`

func lockConversationRelation(ctx context.Context, tx pgx.Tx, actor domain.User, conversationID string) (string, error) {
	var recipientID, relationID, grantID string
	err := tx.QueryRow(ctx, `select case when c.tutor_id=$3 then coalesce(c.guardian_id,c.student_id)::text else c.tutor_id::text end,
		r.id::text,coalesce(c.guardian_chat_grant_id::text,'')
		from conversations c join relations r on `+conversationTeachingRelation+`
		where `+conversationListAccess+` and c.id=$4 for share of r`,
		actor.OrganizationID, string(actor.Role), actor.ID, conversationID).Scan(&recipientID, &relationID, &grantID)
	if err != nil {
		return "", catalogError(err)
	}
	if grantID != "" {
		if err := lockGuardianGrant(ctx, tx, grantID, relationID); err != nil {
			return "", err
		}
	}
	return recipientID, nil
}

func authorizeConversation(ctx context.Context, q catalogQuerier, actor domain.User, conversationID string) error {
	if !platform.ValidUUID(conversationID) {
		return apperr.ErrBadRequest
	}
	var ok bool
	err := q.QueryRow(ctx, `select exists(select 1 from conversations c where `+conversationListAccess+` and c.id=$4)`,
		actor.OrganizationID, string(actor.Role), actor.ID, conversationID).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.ErrNotFound
	}
	return nil
}

func (s *Store) getAssignmentForActor(ctx context.Context, actor domain.User, assignmentID string) (domain.Assignment, error) {
	if !platform.ValidUUID(assignmentID) {
		return domain.Assignment{}, apperr.ErrBadRequest
	}
	row := s.db.QueryRow(ctx, `
		select a.id::text, a.tutor_id::text, a.student_id::text, student.display_name, a.title, a.subject, a.topic, a.body,
		  a.status, a.due_at, a.max_score, sub.score, coalesce(sub.feedback, ''), coalesce(sub.answer, ''), coalesce(sub.submission_revision, 0), a.created_at,a.kind,`+assignmentMaterialJSON+`,`+assignmentHTMLJSON+`,`+assignmentFilesJSON+`,not `+assignmentHasActiveRelation+`
		from assignments a
		join users student on student.id=a.student_id
		left join assignment_submissions sub on sub.assignment_id=a.id and sub.student_id=a.student_id
		left join material_assignments ma on ma.assignment_id=a.id
		where a.id=$1 and a.organization_id=$2 and ($3='admin' or a.tutor_id=$4 or a.student_id=$4)
		and ($3<>'student' or `+assignmentVisibleToStudent+`)
		and ((a.kind='text' and not exists(select 1 from html_assignment_links h where h.assignment_id=a.id))
			or ($3 in ('tutor','student') and `+assignmentHasActiveRelation+`))
	`, assignmentID, actor.OrganizationID, string(actor.Role), actor.ID)
	var item domain.Assignment
	if err := row.Scan(&item.ID, &item.TutorID, &item.StudentID, &item.StudentName, &item.Title, &item.Subject, &item.Topic, &item.Body, &item.Status, &item.DueAt, &item.MaxScore, &item.Score, &item.Feedback, &item.Answer, &item.SubmissionRevision, &item.CreatedAt, &item.Kind, &item.Material, &item.HTML, &item.Files, &item.ReadOnly); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Assignment{}, apperr.ErrNotFound
		}
		return domain.Assignment{}, err
	}
	return item, nil
}

func limit(value string, max int) string {
	value = strings.TrimSpace(value)
	if len(value) <= max {
		return value
	}
	return value[:max]
}

func validEmail(email string) bool {
	if email == "" || len(email) > 254 || strings.ContainsAny(email, "\r\n") {
		return false
	}
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email
}

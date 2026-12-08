package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

// Versions identify the terms and privacy notice shown together on registration.
const termsVersion = "2026-11-29"
const privacyVersion = "2026-11-29"

type AccountPolicyConsent struct {
	TermsVersion   string    `json:"terms_version"`
	PrivacyVersion string    `json:"privacy_version"`
	AcceptedAt     time.Time `json:"accepted_at"`
}

func (s *Store) AccountPolicyConsents(ctx context.Context, actor domain.User) ([]AccountPolicyConsent, error) {
	return catalogJSON[[]AccountPolicyConsent](ctx, s.db, `select coalesce(jsonb_agg(to_jsonb(c) order by accepted_at),'[]'::jsonb) from (
		select a.terms_version,a.privacy_version,a.accepted_at from account_policy_consents a
		join users u on u.id=a.user_id where a.user_id=$1 and u.organization_id=$2
	) c`, actor.ID, actor.OrganizationID)
}

func (s *Store) RequestAccountDeletion(ctx context.Context, actor domain.User) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var found string
	if err := tx.QueryRow(ctx, `select id::text from users where id=$1 and organization_id=$2 and erased_at is null for update`,
		actor.ID, actor.OrganizationID).Scan(&found); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		}
		return err
	}
	result, err := tx.Exec(ctx, `insert into account_deletion_requests(user_id) values ($1) on conflict(user_id) do nothing`, actor.ID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 1 {
		if err := insertAudit(ctx, tx, actor, "account.deletion_requested", "user", actor.ID, nil); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) AccountDeletionRequestedAt(ctx context.Context, actor domain.User) (*time.Time, error) {
	var requested time.Time
	err := s.db.QueryRow(ctx, `select d.requested_at from account_deletion_requests d
		join users u on u.id=d.user_id where d.user_id=$1 and u.organization_id=$2`, actor.ID, actor.OrganizationID).Scan(&requested)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &requested, err
}

// AccountDataExport selects only account-owned data. File URLs point to the
// original download handlers, where permissions and any reauthentication are
// checked again when the user opens the link.
func (s *Store) AccountDataExport(ctx context.Context, actor domain.User, session string) (json.RawMessage, error) {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var billing bool
	if err := tx.QueryRow(ctx, `select exists(select 1 from sessions s where `+billingSession+`
		and s.family_billing_verified_at>statement_timestamp()-interval '5 minutes')`,
		platform.TokenHash(session), actor.ID, actor.OrganizationID).Scan(&billing); err != nil {
		return nil, err
	}
	history := json.RawMessage(`[]`)
	if actor.Role == domain.RoleStudent {
		history, err = catalogJSON[json.RawMessage](ctx, tx, accountLearningHistorySQL, catalogArgs(actor)...)
		if err != nil {
			return nil, err
		}
	}
	out, err := catalogJSON[json.RawMessage](ctx, tx, accountDataExportSQL,
		actor.ID, actor.OrganizationID, string(actor.Role), actor.ID, billing, history)
	if err != nil {
		return nil, err
	}
	if err := insertAudit(ctx, tx, actor, "account.data_exported", "user", actor.ID, nil); err != nil {
		return nil, err
	}
	return out, tx.Commit(ctx)
}

// A review inherits access from its source attempt.
const accountLearningHistorySQL = `
	with owned_attempts as (
		select id,lesson_id,assignment_id,mode,started_at,completed_at from learning_attempts where student_id=$2
	), readable_roots as (
		select la.id,la.lesson_id from owned_attempts la join assignments a on a.id=la.assignment_id
		where a.organization_id=$1 and a.student_id=$2 and a.kind='material' and a.status<>'archived'
			and ` + assignmentVisibleToStudent + ` and ` + assignmentHasActiveRelation + `
		union all
		select la.id,la.lesson_id` + studySessionFrom + `join owned_attempts owned on owned.id=la.id
		where ` + studySessionAccess + ` and owned.assignment_id is null
			and not exists(select 1 from learning_review_sessions rs where rs.learning_attempt_id=la.id)
		union all
		select la.id,la.lesson_id` + catalogLessonFrom + `join owned_attempts la on la.lesson_id=l.id
		where ` + catalogLessonAccess + ` and v.id=l.published_version_id and la.assignment_id is null
			and not exists(select 1 from study_sessions ss where ss.learning_attempt_id=la.id)
			and not exists(select 1 from learning_review_sessions rs where rs.learning_attempt_id=la.id)
	), readable_attempts as (
		select id from readable_roots
		union all
		select la.id from readable_roots source
		join learning_review_sessions rs on rs.source_run_id=source.id
		join owned_attempts la on la.id=rs.learning_attempt_id and la.lesson_id=source.lesson_id
		where la.assignment_id is null
	)
	select coalesce(jsonb_agg(jsonb_build_object('id',la.id,'lesson_id',la.lesson_id,
		'study_session_id',ss.id,'mode',la.mode,'started_at',la.started_at,'completed_at',la.completed_at)
		order by la.started_at,la.id),'[]'::jsonb)
	from readable_attempts allowed join owned_attempts la on la.id=allowed.id
	left join study_sessions ss on ss.learning_attempt_id=la.id and ss.student_id=$2`

const accountDataExportSQL = `
	with conversations_for_actor as (
		select c.id from conversations c join relations r on ` + conversationTeachingRelation + `
		where c.organization_id=$2 and $1 in(c.tutor_id,c.student_id)
	), owned_assignments as (
		select a.id,a.kind,a.title,a.subject,a.topic,a.status,a.created_at,a.due_at,
			case when a.tutor_id=$1 then a.body end as authored_body,
			s.answer,s.score,s.feedback,s.submitted_at,s.graded_at
		from assignments a
		left join assignment_submissions s on s.assignment_id=a.id and s.student_id=$1 and s.organization_id=$2
		where a.organization_id=$2 and (($3 in ('tutor','admin') and a.tutor_id=$1)
			or ($3='student' and a.student_id=$1 and ` + assignmentVisibleToStudent + `))
			and (a.kind<>'material' or a.status<>'archived')
			and ((a.kind='text' and not exists(select 1 from html_assignment_links h where h.assignment_id=a.id))
				or ($3 in ('tutor','student') and ` + assignmentHasActiveRelation + `))
	)
	select jsonb_build_object(
		'format',2,
		'profile',jsonb_build_object('id',u.id,'organization_id',u.organization_id,'email',u.email,'display_name',u.display_name,'role',u.role,
			'locale',u.locale,'timezone',u.timezone,'created_at',u.created_at,'email_verified',u.email_verified_at is not null),
		'consents',coalesce((select jsonb_agg(jsonb_build_object('terms_version',c.terms_version,
			'privacy_version',c.privacy_version,'accepted_at',c.accepted_at) order by c.accepted_at)
			from account_policy_consents c where c.user_id=u.id),'[]'::jsonb),
		'messages',coalesce((select jsonb_agg(jsonb_build_object('id',m.id,'conversation_id',m.conversation_id,
			'body',m.body,'created_at',m.created_at) order by m.created_at,m.id)
			from messages m join conversations_for_actor c on c.id=m.conversation_id
			where m.organization_id=$2 and m.author_id=$1),'[]'::jsonb),
		'chat_attachments',coalesce((select jsonb_agg(jsonb_build_object('id',f.id,'filename',f.filename,
			'content_type',f.content_type,'size',f.size_bytes,'created_at',f.created_at,
			'download_path','/api/v1/messages/conversations/'||f.conversation_id||'/files/'||f.id) order by f.created_at,f.id)
			from chat_files f join conversations_for_actor c on c.id=f.conversation_id where f.organization_id=$2
			and f.owner_id=$1 and (f.attached_at is not null or f.expires_at>statement_timestamp())),'[]'::jsonb),
		'assignment_history',coalesce((select jsonb_agg(jsonb_strip_nulls(to_jsonb(a)) order by a.created_at,a.id)
			from owned_assignments a),'[]'::jsonb),
		'assignment_attachments',coalesce((select jsonb_agg(jsonb_build_object('id',f.id,'filename',f.filename,
			'content_type',f.content_type,'size',f.size_bytes,'purpose',f.purpose,
			'download_path','/api/v1/assignments/'||a.id||'/files/'||f.id) order by a.created_at,a.id,f.position)
			from assignment_files f join assignments a on a.id=f.assignment_id where ` + assignmentFilesAccess + `
			and (($3='tutor' and f.purpose='condition') or ($3='student' and f.purpose='submission'))),'[]'::jsonb),
		'learning_history',$6::jsonb,
		'receipts_available',$5::boolean,
		'receipts',coalesce((select jsonb_agg(jsonb_build_object('id',p.id,'lessons',p.lessons,
			'price_kopecks',p.price_kopecks,'status',p.status,'created_at',p.created_at,
			'decided_at',p.decided_at,'download_path','/api/v1/family/payments/'||p.id||'/receipt')
			order by p.created_at,p.id) from family_lesson_payments p join relations r on r.id=p.relation_id
			where $5 and p.guardian_id=$1 and r.organization_id=$2 and r.status='active'
			and exists(select 1 from guardian_links g where g.organization_id=$2 and g.guardian_id=$1
				and g.student_id=r.student_id and g.status='active')),'[]'::jsonb)
	) from users u where u.id=$1 and u.organization_id=$2 and u.role=$3 and u.erased_at is null`

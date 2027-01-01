package store

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"tutor-platform/services/core/internal/telegram"
	"tutor-platform/services/core/internal/vk"
)

const (
	learningTelegramBatch      = 8
	learningTelegramLease      = 120 * time.Second
	learningTelegramSendLimit  = 8 * time.Second
	learningTelegramMaxAttempt = 5
)

type LearningTelegramSender interface {
	Send(context.Context, int64, string, string, string) error
}

type LearningVKSender interface {
	SendNotification(context.Context, int64, int64, string, string, string) error
}

type sendLearningNotification func(ctx context.Context, chatID, deliveryID int64, message, button, target string) error

// Only these fixed provider names choose SQL identifiers. The event source and
// audience rules are shared, while each provider owns its delivery state.
var (
	telegramDeliverySQL = strings.NewReplacer("notification_queue_", "learning_telegram_", "notification_expanded_at", "expanded_at")
	vkDeliverySQL       = strings.NewReplacer("notification_queue_", "learning_vk_", "notification_expanded_at", "vk_expanded_at")
)

type learningNotificationQueue struct {
	*Store
	channel string
	sql     *strings.Replacer
}

func (s *Store) telegramNotificationQueue() learningNotificationQueue {
	return learningNotificationQueue{s, "telegram", telegramDeliverySQL}
}

func (s *Store) vkNotificationQueue() learningNotificationQueue {
	return learningNotificationQueue{s, "vk", vkDeliverySQL}
}

type learningNotificationJob struct {
	id      int64
	kind    string
	attempt int
}

type learningNotificationDelivery struct {
	entityID, studentID, timezone, role, messageKind string
	chatID                                           int64
	scheduledFor, targetAt                           time.Time
}

// Both expansion and the last read before sending use the same authorization query.
// All participants, roles and destinations come from the current website records.
const learningNotificationAudience = `
	select distinct on (u.id) connection.chat_id, connection.connected_at, u.id as account_id, participant.role, u.timezone,
	       target.student_id, target.target_at
	from (
		select a.organization_id, a.student_id, a.tutor_id, a.due_at as target_at
		from assignments a where a.id=e.entity_id
		  and e.kind in ('assignment_assigned','assignment_due','assignment_overdue','assignment_submitted','assignment_revision','assignment_graded')
		  and a.status not in ('draft','archived')
		  and (e.kind<>'assignment_due' or (a.learning_telegram_version=e.version and a.due_at=e.scheduled_for
		      and a.status in ('assigned','revision') and a.due_at>statement_timestamp()))
		  and (e.kind<>'assignment_overdue' or (a.learning_telegram_version=e.version and a.status in ('assigned','revision','overdue') and a.due_at<=statement_timestamp()))
		union all
		select l.organization_id, l.student_id, l.tutor_id, l.starts_at
		from lessons l where l.id=e.entity_id and l.learning_telegram_version=e.version
		  and ((e.kind='payment_due' and repet_needs_payment(l.id,statement_timestamp()))
          or (e.kind='lesson_cancelled' and l.status='cancelled')
		    or (e.kind='lesson_rescheduled' and l.status='scheduled')
		    or (e.kind='lesson_reminder' and l.status='scheduled' and l.actual_started_at is null
		        and l.starts_at=e.scheduled_for and l.starts_at>statement_timestamp()))
		union all
		select payment_relation.organization_id, payment_relation.student_id, payment_relation.tutor_id, p.created_at
		from family_lesson_payments p join relations payment_relation on payment_relation.id=p.relation_id
		where e.kind='family_payment_requested' and p.id=e.entity_id and p.status='pending'
        union all
        select l.organization_id,l.student_id,l.tutor_id,coalesce(l.actual_finished_at,l.actual_started_at)
        from lessons l join relations lr on lr.id=l.relation_id and lr.status='active'
        where l.id=e.entity_id and (
           (e.kind='lesson_started' and l.actual_started_at is not null and l.status='scheduled')
           or (e.kind in ('lesson_finished','balance_last','balance_empty','lesson_unpaid') and l.status='completed')
           or (e.kind='lesson_debt_reminder' and l.status='completed'
             and exists(select from lesson_billing_entries debit where debit.lesson_id=l.id and debit.kind='awaiting')
             and not exists(select from family_lesson_payments p where p.relation_id=lr.id and p.status='pending')))
        union all
        select pr.organization_id,pr.student_id,pr.tutor_id,p.decided_at
        from family_lesson_payments p join relations pr on pr.id=p.relation_id and pr.status='active'
        where p.id=e.entity_id and e.kind in ('payment_confirmed','payment_rejected') and e.kind='payment_'||p.status
	) target
	join relations r on r.organization_id=target.organization_id and r.tutor_id=target.tutor_id
	                and r.student_id=target.student_id and r.status='active'
	cross join lateral (
		select target.student_id as id, 'student' as role where e.kind not in ('assignment_submitted','family_payment_requested','lesson_started')
 and (e.kind<>'payment_due' or r.self_payment)
 and (e.kind not in ('payment_confirmed','payment_rejected') or exists(select from family_lesson_payments fp where fp.id=e.entity_id and fp.guardian_id=target.student_id))
		union all
		select target.tutor_id, 'tutor' where e.kind in ('assignment_submitted','lesson_reminder','lesson_rescheduled','lesson_cancelled','family_payment_requested')
		union all
		select distinct g.guardian_id, 'guardian' from guardian_links g
		where g.organization_id=target.organization_id and g.student_id=target.student_id and g.status='active'
		  and (e.kind in ('payment_due','assignment_graded','lesson_reminder','lesson_rescheduled','lesson_cancelled','lesson_started','lesson_finished','balance_last','balance_empty','lesson_unpaid','lesson_debt_reminder','payment_confirmed','payment_rejected')
			or (e.kind in ('assignment_assigned','assignment_due','assignment_overdue','assignment_submitted','assignment_revision')
				and exists(select from file_homework h where h.assignment_id=e.entity_id)))
 and (e.kind not in ('payment_confirmed','payment_rejected') or exists(select from family_lesson_payments fp where fp.id=e.entity_id and fp.guardian_id=g.guardian_id))
		  and (e.timing<>'immediate' or g.accepted_at<=e.occurred_at)
		  and exists(select 1 from users child where child.id=target.student_id and child.role='student')
	) participant
	join users u on u.id=participant.id and u.organization_id=target.organization_id
	            and (participant.role='guardian' or u.role=participant.role)
	join notification_queue_connections connection on connection.account_id=u.id and connection.unavailable_at is null
	left join notification_queue_preferences pref on pref.account_id=u.id
	where case e.kind
		when 'assignment_submitted' then coalesce(pref.reviews,true)
		when 'assignment_graded' then coalesce(pref.reviews,true)
		when 'assignment_assigned' then coalesce(pref.assignments,true)
		when 'assignment_due' then coalesce(pref.assignments,true)
		when 'assignment_overdue' then coalesce(pref.assignments,true)
		when 'assignment_revision' then coalesce(pref.assignments,true)
		when 'family_payment_requested' then true
		else coalesce(pref.lessons,true)
	end
 and (e.timing<>'immediate' or (connection.connected_at<=e.occurred_at and e.scheduled_for>statement_timestamp()-interval '1 day'))`

// Prioritize the participant's own calendar if they also have family access to the same lesson.
const learningNotificationAudienceOrder = ` order by u.id,(participant.role='guardian')`

const expandLearningNotificationSQL = `
	with schedule(timing, lead) as (values
		('immediate', interval '0'), ('homework', $1::bigint * interval '1 second'), ('lesson', $2::bigint * interval '1 second')
	), pending as materialized (
		select e.*, schedule.lead from schedule
		cross join lateral (
			select * from learning_telegram_events e
			where e.notification_expanded_at is null and e.timing=schedule.timing and e.scheduled_for<=statement_timestamp()+schedule.lead
			order by e.scheduled_for,e.id limit $3 for update skip locked
		) e
	), fanout as (
		insert into notification_queue_deliveries(event_id,recipient_id,connected_at,scheduled_for)
		select e.id,audience.account_id,audience.connected_at,greatest(e.scheduled_for-e.lead,e.occurred_at)
		from pending e cross join lateral (` + learningNotificationAudience + learningNotificationAudienceOrder + `) audience
		on conflict(event_id,recipient_id) do nothing
	)
	update learning_telegram_events event set notification_expanded_at=statement_timestamp() from pending where event.id=pending.id`

func (q learningNotificationQueue) expand(ctx context.Context, assignmentLead, lessonLead time.Duration) error {
	_, err := q.db.Exec(ctx, q.sql.Replace(expandLearningNotificationSQL), int64(assignmentLead/time.Second), int64(lessonLead/time.Second), learningTelegramBatch)
	return err
}

func (q learningNotificationQueue) claim(ctx context.Context) ([]learningNotificationJob, error) {
	rows, err := q.db.Query(ctx, q.sql.Replace(`
		with ready as (
			select d.id from notification_queue_deliveries d
			where d.state in ('queued','leased') and d.available_at<=statement_timestamp()
			and exists(select 1 from notification_queue_cooldown where blocked_until<=statement_timestamp())
			order by d.available_at,d.id limit $1 for update skip locked
		)
		update notification_queue_deliveries d set state='leased', attempt=d.attempt+1,
		       available_at=statement_timestamp()+$2::bigint*interval '1 second'
		from ready,learning_telegram_events e where d.id=ready.id and e.id=d.event_id
		returning d.id,e.kind,d.attempt`), learningTelegramBatch, int64(learningTelegramLease/time.Second))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (learningNotificationJob, error) {
		var job learningNotificationJob
		err := row.Scan(&job.id, &job.kind, &job.attempt)
		return job, err
	})
}

func (q learningNotificationQueue) prepare(ctx context.Context, job learningNotificationJob) (learningNotificationDelivery, *time.Time, error) {
	var delivery learningNotificationDelivery
	var blockedUntil *time.Time
	err := q.db.QueryRow(ctx, q.sql.Replace(`
		select e.entity_id::text,coalesce(recipient.student_id::text,''),coalesce(recipient.role,''),
               -- Always deliver completion. Suppress only the obsolete top-up text.
               case when (e.kind not in ('balance_last','balance_empty','lesson_unpaid') or exists(
 select from lessons ll cross join lateral repet_balance(ll.relation_id) b where ll.id=e.entity_id and b.pending=0
 and ((e.kind='balance_last' and b.credited-b.used=1) or (e.kind='balance_empty' and b.credited=b.used) or
 (e.kind='lesson_unpaid' and exists(select from lesson_billing_entries where lesson_id=ll.id and kind='awaiting'))))) then e.kind else 'lesson_finished' end,
		       coalesce(recipient.timezone,''),coalesce(recipient.chat_id,0),d.scheduled_for,
		       coalesce(recipient.target_at,e.scheduled_for),
		       (select blocked_until from notification_queue_cooldown where blocked_until>statement_timestamp())
		from notification_queue_deliveries d join learning_telegram_events e on e.id=d.event_id
		left join lateral (`+learningNotificationAudience+` and u.id=d.recipient_id and connection.connected_at=d.connected_at`+learningNotificationAudienceOrder+`) recipient on true
		where d.id=$1 and d.attempt=$2 and d.state='leased' and d.available_at>statement_timestamp()`), job.id, job.attempt).
		Scan(&delivery.entityID, &delivery.studentID, &delivery.role, &delivery.messageKind, &delivery.timezone, &delivery.chatID, &delivery.scheduledFor, &delivery.targetAt, &blockedUntil)
	return delivery, blockedUntil, err
}

func (q learningNotificationQueue) settle(ctx context.Context, job learningNotificationJob, state, outcome string, retry, cooldown time.Duration) (bool, error) {
	var settled bool
	err := q.db.QueryRow(ctx, q.sql.Replace(`
		with settled as (
			update notification_queue_deliveries set state=$3,outcome=$4,
			       available_at=statement_timestamp()+$5::bigint*interval '1 second',
			       finished_at=case when $3<>'queued' then statement_timestamp() end
			where id=$1 and state='leased' and attempt=$2 returning recipient_id,connected_at
		), unavailable as (
			update notification_queue_connections c set unavailable_at=statement_timestamp() from settled
			where $4='unavailable' and c.account_id=settled.recipient_id and c.connected_at=settled.connected_at
		), throttle as (
			update notification_queue_cooldown
			set blocked_until=greatest(blocked_until,statement_timestamp()+$6::bigint*interval '1 second')
			where $6>0
		)
		select exists(select 1 from settled)`), job.id, job.attempt, state, outcome, telegramSeconds(retry), telegramSeconds(cooldown)).Scan(&settled)
	return settled, err
}

func telegramSeconds(delay time.Duration) int64 {
	seconds := int64(delay / time.Second)
	if delay%time.Second > 0 {
		seconds++
	}
	return seconds
}

func (q learningNotificationQueue) deliver(ctx context.Context, log *slog.Logger, sender sendLearningNotification, site string, job learningNotificationJob) error {
	delivery, blockedUntil, err := q.prepare(ctx, job)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	state, outcome := "skipped", "ineligible"
	var retry, cooldown time.Duration
	switch {
	case delivery.chatID == 0:
	case job.attempt > learningTelegramMaxAttempt:
		state, outcome = "failed", "lease_attempts_exhausted"
	case blockedUntil != nil:
		_, err := q.db.Exec(ctx, q.sql.Replace(`update notification_queue_deliveries set state='queued',attempt=attempt-1,available_at=$3
			where id=$1 and attempt=$2 and state='leased'`), job.id, job.attempt, *blockedUntil)
		return err
	default:
		message, button, path := delivery.message(delivery.messageKind)
		sendCtx, cancel := context.WithTimeout(ctx, learningTelegramSendLimit)
		err = sender(sendCtx, delivery.chatID, job.id, message, button, site+path)
		cancel()
		state, outcome, retry, cooldown = learningNotificationResult(err, job, q.channel)
	}

	// Persist a known provider result even during a graceful shutdown.
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	settled, err := q.settle(finishCtx, job, state, outcome, retry, cooldown)
	if err != nil || !settled {
		return err
	}
	if q.channel == "telegram" {
		q.observeLearningTelegramDelivery(state, outcome, time.Since(delivery.scheduledFor))
	}
	if state == "failed" || state == "queued" {
		log.Warn("learning notification delivery", "channel", q.channel, "job_id", job.id, "event", job.kind, "attempt", job.attempt, "outcome", outcome)
	}
	return nil
}

func learningNotificationResult(err error, job learningNotificationJob, channel string) (state, outcome string, retry, cooldown time.Duration) {
	if err == nil {
		return "sent", "delivered", 0, 0
	}
	// Small deterministic jitter spreads independent retries without retaining per-job state.
	retry = (15 * time.Second) << (job.attempt - 1)
	retry += time.Duration(job.id%7) * time.Second
	outcome = "transport_error"
	status, retryAfter := learningNotificationStatus(err)
	switch {
	case status == 0:
	case status == 403:
		return "failed", "unavailable", 0, 0
	case status == 429:
		outcome = "rate_limited"
		cooldown = max(time.Second, retryAfter)
		retry = max(retry, cooldown)
	case status >= 500 || status == 408:
		outcome = channel + "_temporary"
	default:
		return "failed", channel + "_rejected", 0, 0
	}
	if job.attempt >= learningTelegramMaxAttempt {
		return "failed", outcome, 0, cooldown
	}
	return "queued", outcome, retry, cooldown
}

func learningNotificationStatus(err error) (int, time.Duration) {
	var telegramError *telegram.BotAPIError
	if errors.As(err, &telegramError) {
		return telegramError.Status, telegramError.RetryAfter
	}
	var vkError *vk.BotAPIError
	if errors.As(err, &vkError) {
		return vkError.Status, vkError.RetryAfter
	}
	return 0, 0
}

func (d learningNotificationDelivery) message(kind string) (message, button, path string) {
	if kind == "family_payment_requested" {
		return "Новый чек на проверку в «Репете».", "Открыть в Репете", "/family?view=payments#payment-queue"
	}
	zone, err := time.LoadLocation(d.timezone)
	if err != nil {
		zone = time.UTC
	}
	at := d.targetAt.In(zone)
	when := at.Format("02.01.2006 в 15:04")
	assignment := "/tasks/" + d.entityID
	calendar := "/calendar?" + url.Values{"view": {"day"}, "date": {at.Format("2006-01-02")}, "lesson": {d.entityID}}.Encode()
	if d.role == "guardian" {
		family := "/family/" + d.studentID
		assignment = family + "?" + url.Values{"view": {"assignments"}, "assignment": {d.entityID}}.Encode()
		calendar = family + "?" + url.Values{"view": {"lessons"}, "lesson": {d.entityID}}.Encode()
	}
	switch kind {
	case "payment_due":
		path := "/family#billing"
		if d.role == "guardian" {
			path = "/family/" + d.studentID + "?view=billing"
		}
		return "Занятие " + when + " пока не оплачено.", "Открыть баланс", path
	case "lesson_debt_reminder":
		path := "/family#billing"
		if d.role == "guardian" {
			path = "/family/" + d.studentID + "?view=billing"
		}
		return "Проведённое занятие ожидает оплаты.", "Открыть баланс", path
	case "payment_confirmed", "payment_rejected":
		path := "/family#billing"
		if d.role == "guardian" {
			path = "/family/" + d.studentID + "?view=billing"
		}
		msg := "Перевод подтверждён. Баланс обновлён."
		if kind == "payment_rejected" {
			msg = "Оплата отклонена. Подробности в кабинете."
		}
		return msg, "Посмотреть оплату", path
	case "lesson_started":
		return "Занятие началось " + when + ".", "К занятию", calendar
	case "lesson_finished":
		return "Занятие завершено " + when + ".", "К занятию", calendar
	case "balance_last", "balance_empty", "lesson_unpaid":
		path := "/family#billing"
		if d.role == "guardian" {
			path = "/family/" + d.studentID + "?view=billing"
		}
		msg := map[string]string{"balance_last": "Осталось одно оплаченное занятие.", "balance_empty": "Оплаченные занятия закончились.", "lesson_unpaid": "Урок ожидает оплаты."}
		return "Занятие завершено. " + msg[kind], "Проверить баланс", path
	case "assignment_assigned":
		return "В «Репете» появилось новое задание.", "Открыть задание", assignment
	case "assignment_due":
		return "Срок сдачи задания — " + when + ".", "Открыть задание", assignment
	case "assignment_overdue":
		return "Срок сдачи задания прошёл.", "Открыть задание", assignment
	case "assignment_submitted":
		if d.role == "guardian" {
			return "Работа отправлена преподавателю.", "Посмотреть статус", assignment
		}
		return "В «Репете» появилась работа на проверку.", "Проверить работу", assignment
	case "assignment_revision":
		return "Преподаватель вернул работу на доработку. Откройте задание, чтобы прочитать комментарий.", "Открыть задание", assignment
	case "assignment_graded":
		return "Работа проверена. Результат доступен в «Репете».", "Посмотреть результат", assignment
	case "lesson_reminder":
		return "Занятие начнётся " + when + ".", "Открыть занятие", calendar
	case "lesson_rescheduled":
		return "Занятие перенесено на " + when + ".", "Открыть календарь", calendar
	case "lesson_cancelled":
		return "Занятие отменено. Расписание доступно в «Репете».", "Открыть календарь", calendar
	}
	panic("invalid learning notification event") // Constrained by the queue schema.
}

func (s *Store) RunLearningNotifications(ctx context.Context, log *slog.Logger, telegramSender LearningTelegramSender, vkSender LearningVKSender, site string, assignmentLead, lessonLead time.Duration) {
	var workers sync.WaitGroup
	if telegramSender != nil {
		workers.Go(func() {
			s.telegramNotificationQueue().run(ctx, log, func(ctx context.Context, chatID, _ int64, message, button, target string) error {
				return telegramSender.Send(ctx, chatID, message, button, target)
			}, site, assignmentLead, lessonLead)
		})
	}
	if vkSender != nil {
		workers.Go(func() {
			s.vkNotificationQueue().run(ctx, log, vkSender.SendNotification, site, assignmentLead, lessonLead)
		})
	}
	defer workers.Wait()

	prune := time.NewTimer(0)
	defer prune.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-prune.C:
			pruneCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := s.pruneLearningNotifications(pruneCtx)
			cancel()
			if err != nil && ctx.Err() == nil {
				log.Warn("learning notifications queue cleanup failed")
			}
			prune.Reset(time.Minute)
		}
	}
}

func (q learningNotificationQueue) run(ctx context.Context, log *slog.Logger, sender sendLearningNotification, site string, assignmentLead, lessonLead time.Duration) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			q.process(ctx, log, sender, site, assignmentLead, lessonLead)
		}
	}
}

func (q learningNotificationQueue) process(ctx context.Context, log *slog.Logger, sender sendLearningNotification, site string, assignmentLead, lessonLead time.Duration) {
	claimCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := q.expand(claimCtx, assignmentLead, lessonLead); err != nil {
		log.Warn("learning notification event expansion failed", "channel", q.channel)
		return
	}
	jobs, err := q.claim(claimCtx)
	if err != nil {
		log.Warn("learning notification queue claim failed", "channel", q.channel)
		return
	}
	for _, job := range jobs {
		if ctx.Err() != nil {
			break
		}
		jobCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		err := q.deliver(jobCtx, log, sender, site, job)
		cancel()
		if err != nil {
			log.Warn("learning notification queue processing failed", "channel", q.channel, "job_id", job.id, "event", job.kind, "attempt", job.attempt)
		}
	}
}

func (q learningNotificationQueue) pruneDeliveries(ctx context.Context) error {
	_, err := q.db.Exec(ctx, q.sql.Replace(`
		with stale as (
			select id from notification_queue_deliveries where state in ('queued','leased')
			and scheduled_for<statement_timestamp()-interval '1 day' and available_at<=statement_timestamp()
			order by available_at,id limit 250 for update skip locked
		), expired as (
			select id from notification_queue_deliveries where finished_at<statement_timestamp()-interval '7 days'
			order by finished_at,id limit 250 for update skip locked
		), mark_stale as (
			update notification_queue_deliveries set state='skipped',outcome='expired',finished_at=statement_timestamp()
			from stale where notification_queue_deliveries.id=stale.id
		)
		delete from notification_queue_deliveries using expired where notification_queue_deliveries.id=expired.id`))
	return err
}

func (s *Store) pruneLearningNotifications(ctx context.Context) error {
	for _, queue := range []learningNotificationQueue{s.telegramNotificationQueue(), s.vkNotificationQueue()} {
		if err := queue.pruneDeliveries(ctx); err != nil {
			return err
		}
	}
	_, err := s.db.Exec(ctx, `
		with stale as (
			select e.id from learning_telegram_events e
			where e.scheduled_for<statement_timestamp()-interval '1 day'
			and (greatest(e.expanded_at,e.vk_expanded_at) is null
			     or greatest(e.expanded_at,e.vk_expanded_at)<statement_timestamp()-interval '7 days')
			and not exists(select 1 from learning_telegram_deliveries d where d.event_id=e.id)
			and not exists(select 1 from learning_vk_deliveries d where d.event_id=e.id)
			order by e.scheduled_for,e.id limit 250 for update skip locked
		)
		delete from learning_telegram_events using stale where learning_telegram_events.id=stale.id`)
	if err != nil {
		return err
	}
	return errors.Join(s.PruneLearningTelegramLinks(ctx), s.PruneLearningVKLinks(ctx), s.PruneTelegramReceiptDrafts(ctx))
}

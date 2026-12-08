package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

var (
	ErrTelegramAccountConflict = errors.New("telegram_account_conflict")
	ErrTelegramLinkExpired     = errors.New("telegram_link_expired")
	ErrVKAccountConflict       = errors.New("vk_account_conflict")
	ErrVKLinkExpired           = errors.New("vk_link_expired")
)

type LearningNotificationConnection struct {
	Available   bool      `json:"available"`
	ConnectedAt time.Time `json:"connected_at"`
}

type LearningNotificationLinkRequest struct {
	ID          string    `json:"id"`
	Status      string    `json:"status"`
	ExpiresAt   time.Time `json:"expires_at"`
	DisplayName string    `json:"display_name,omitempty"`
}

type LearningNotificationPreferences struct {
	Assignments bool `json:"assignments"`
	Reviews     bool `json:"reviews"`
	Lessons     bool `json:"lessons"`
}

type LearningNotificationState struct {
	Enabled     bool                             `json:"enabled"`
	Connection  *LearningNotificationConnection  `json:"connection"`
	Request     *LearningNotificationLinkRequest `json:"request"`
	Preferences LearningNotificationPreferences  `json:"preferences"`
}

type (
	LearningTelegramConnection  = LearningNotificationConnection
	LearningTelegramLinkRequest = LearningNotificationLinkRequest
	LearningTelegramPreferences = LearningNotificationPreferences
	LearningTelegramState       = LearningNotificationState
)

type learningNotificationAccountSchema struct {
	names           *strings.Replacer
	accountConflict error
	linkExpired     error
}

// Only the fixed schemas below supply SQL identifiers. Request values use placeholders.
var (
	telegramAccountSchema = learningNotificationAccountSchema{
		names: strings.NewReplacer(
			"{{connections}}", "learning_telegram_connections",
			"{{requests}}", "learning_telegram_link_requests",
			"{{preferences}}", "learning_telegram_preferences",
			"{{external_user_id}}", "telegram_user_id",
		),
		accountConflict: ErrTelegramAccountConflict,
		linkExpired:     ErrTelegramLinkExpired,
	}
	vkAccountSchema = learningNotificationAccountSchema{
		names: strings.NewReplacer(
			"{{connections}}", "learning_vk_connections",
			"{{requests}}", "learning_vk_link_requests",
			"{{preferences}}", "learning_vk_preferences",
			"{{external_user_id}}", "vk_user_id",
		),
		accountConflict: ErrVKAccountConflict,
		linkExpired:     ErrVKLinkExpired,
	}
)

type LearningNotificationAccounts struct {
	store  *Store
	schema learningNotificationAccountSchema
}

func (s *Store) LearningTelegramAccounts() LearningNotificationAccounts {
	return LearningNotificationAccounts{store: s, schema: telegramAccountSchema}
}

func (s *Store) LearningVKAccounts() LearningNotificationAccounts {
	return LearningNotificationAccounts{store: s, schema: vkAccountSchema}
}

func (a LearningNotificationAccounts) State(ctx context.Context, actor domain.User) (LearningNotificationState, error) {
	return a.state(ctx, a.store.db, actor.ID)
}

func (a LearningNotificationAccounts) state(ctx context.Context, db catalogQuerier, accountID string) (LearningNotificationState, error) {
	return catalogJSON[LearningNotificationState](ctx, db, a.schema.names.Replace(`select jsonb_build_object(
		'enabled',true,
		'connection',(select jsonb_build_object('available',unavailable_at is null,'connected_at',connected_at)
			from {{connections}} where account_id=$1),
		'request',(select jsonb_build_object(
			'id',id,'status',case when expires_at<=statement_timestamp() then 'expired' else state end,
			'expires_at',expires_at,'display_name',case when expires_at>statement_timestamp() then display_name end)
			from {{requests}} where account_id=$1 and state in ('pending','reserved')),
		'preferences',coalesce((select jsonb_build_object('assignments',assignments,'reviews',reviews,'lessons',lessons)
			from {{preferences}} where account_id=$1),'{"assignments":true,"reviews":true,"lessons":true}'::jsonb)
	)`), accountID)
}

func (a LearningNotificationAccounts) CreateLink(ctx context.Context, actor domain.User) (LearningNotificationState, string, error) {
	code, err := platform.RandomToken(32)
	if err != nil {
		return LearningNotificationState{}, "", err
	}
	state, err := a.changeAccount(ctx, actor, func(tx pgx.Tx) error {
		if err := a.cancelOpenLinks(ctx, tx, actor.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, a.schema.names.Replace(`insert into {{requests}}(account_id,code_hash,expires_at)
			values($1,$2,clock_timestamp()+interval '10 minutes')`), actor.ID, platform.TokenHash(code))
		return err
	})
	if err != nil {
		return LearningNotificationState{}, "", err
	}
	return state, code, nil
}

// ReserveLink is called only by the authenticated polling service.
// The row lock serializes competing chats without ever consuming the code.
func (a LearningNotificationAccounts) ReserveLink(ctx context.Context, code string, userID, chatID int64, displayName string) (string, error) {
	tx, err := a.store.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(context.Background())

	var id, accountID, state string
	var storedUser, storedChat *int64
	var expiresAt time.Time
	err = tx.QueryRow(ctx, a.schema.names.Replace(`select id,account_id,state,expires_at,{{external_user_id}},chat_id
		from {{requests}} where code_hash=$1 for update`), platform.TokenHash(code)).
		Scan(&id, &accountID, &state, &expiresAt, &storedUser, &storedChat)
	if errors.Is(err, pgx.ErrNoRows) || state == "cancelled" {
		return "", apperr.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if storedChat != nil && (*storedChat != chatID || *storedUser != userID) {
		return "", apperr.ErrNotFound
	}
	if state == "consumed" {
		var linked bool
		err := tx.QueryRow(ctx, a.schema.names.Replace(`select exists(select 1 from {{connections}}
			where account_id=$1 and {{external_user_id}}=$2 and chat_id=$3 and unavailable_at is null)`), accountID, userID, chatID).Scan(&linked)
		if err != nil {
			return "", err
		}
		if linked {
			return "linked", nil
		}
		return "", apperr.ErrNotFound
	}
	var now time.Time
	if err := tx.QueryRow(ctx, `select clock_timestamp()`).Scan(&now); err != nil {
		return "", err
	}
	if !expiresAt.After(now) {
		return "", a.schema.linkExpired
	}
	if state == "reserved" {
		return state, nil
	}
	updated, err := tx.Exec(ctx, a.schema.names.Replace(`update {{requests}}
		set state='reserved',{{external_user_id}}=$2,chat_id=$3,display_name=$4
		where id=$1 and expires_at>clock_timestamp()`), id, userID, chatID, displayName)
	if err != nil {
		return "", err
	}
	if updated.RowsAffected() == 0 {
		return "", a.schema.linkExpired
	}
	return "reserved", tx.Commit(ctx)
}

func (a LearningNotificationAccounts) ConfirmLink(ctx context.Context, actor domain.User, id, sessionToken string) (LearningNotificationState, error) {
	if !platform.ValidUUID(id) {
		return LearningNotificationState{}, apperr.ErrNotFound
	}
	return a.changeAccount(ctx, actor, func(tx pgx.Tx) error {
		sessionID, err := lockActiveAccountSession(ctx, tx, actor, sessionToken)
		if err != nil {
			return err
		}
		var state string
		var userID, chatID *int64
		var expired, sameConnection bool
		err = tx.QueryRow(ctx, a.schema.names.Replace(`select r.state,r.expires_at<=clock_timestamp(),r.{{external_user_id}},r.chat_id,
			exists(select 1 from {{connections}} c where c.account_id=r.account_id
				and c.{{external_user_id}}=r.{{external_user_id}} and c.chat_id=r.chat_id)
			from {{requests}} r where r.id=$1 and r.account_id=$2 for update`), id, actor.ID).
			Scan(&state, &expired, &userID, &chatID, &sameConnection)
		if errors.Is(err, pgx.ErrNoRows) || state == "cancelled" {
			return apperr.ErrNotFound
		}
		if err != nil {
			return err
		}
		if state == "consumed" {
			if sameConnection {
				return nil
			}
			return apperr.ErrNotFound
		}
		if expired {
			return a.schema.linkExpired
		}
		if state != "reserved" {
			return apperr.ErrInvalidState
		}

		conn, err := tx.Exec(ctx, a.schema.names.Replace(`insert into {{connections}}(account_id,{{external_user_id}},chat_id)
			values($1,$2,$3) on conflict do nothing`), actor.ID, *userID, *chatID)
		if err != nil {
			return err
		}
		if conn.RowsAffected() == 0 {
			conn, err = tx.Exec(ctx, a.schema.names.Replace(`update {{connections}}
				set connected_at=clock_timestamp(),unavailable_at=null where account_id=$1
				and {{external_user_id}}=$2 and chat_id=$3`), actor.ID, *userID, *chatID)
			if err != nil {
				return err
			}
			if conn.RowsAffected() == 0 {
				return a.schema.accountConflict
			}
		}
		if a.schema.names == telegramAccountSchema.names && actor.Role == domain.RoleTutor {
			if _, err = tx.Exec(ctx, `update learning_telegram_connections c set tutor_mfa_confirmed_at=(
				select clock_timestamp() from account_totp m
				join sessions s on s.id=$2 and s.user_id=m.user_id and s.mfa_verified_at>=m.enabled_at
				join users u on u.id=m.user_id and u.email_verified_at is not null
				where m.user_id=c.account_id) where c.account_id=$1`, actor.ID, sessionID); err != nil {
				return err
			}
		}
		used, err := tx.Exec(ctx, a.schema.names.Replace(`update {{requests}} set state='consumed',display_name=null
			where id=$1 and expires_at>clock_timestamp()`), id)
		if err == nil && used.RowsAffected() == 0 {
			return a.schema.linkExpired
		}
		return err
	})
}

func (a LearningNotificationAccounts) CancelLink(ctx context.Context, actor domain.User, id string) (LearningNotificationState, error) {
	if !platform.ValidUUID(id) {
		return LearningNotificationState{}, apperr.ErrNotFound
	}
	return a.changeAccount(ctx, actor, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, a.schema.names.Replace(`update {{requests}}
			set state='cancelled',display_name=null,{{external_user_id}}=null,chat_id=null
			where id=$1 and account_id=$2 and state in ('pending','reserved','cancelled')`), id, actor.ID)
		if err == nil && result.RowsAffected() == 0 {
			return apperr.ErrNotFound
		}
		return err
	})
}

func (a LearningNotificationAccounts) Disconnect(ctx context.Context, actor domain.User) (LearningNotificationState, error) {
	return a.changeAccount(ctx, actor, func(tx pgx.Tx) error {
		if err := a.cancelOpenLinks(ctx, tx, actor.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, a.schema.names.Replace(`delete from {{connections}} where account_id=$1`), actor.ID)
		return err
	})
}

func (a LearningNotificationAccounts) cancelOpenLinks(ctx context.Context, tx pgx.Tx, accountID string) error {
	_, err := tx.Exec(ctx, a.schema.names.Replace(`update {{requests}}
		set state='cancelled',display_name=null,{{external_user_id}}=null,chat_id=null
		where account_id=$1 and state in ('pending','reserved')`), accountID)
	return err
}

func (a LearningNotificationAccounts) SetPreferences(ctx context.Context, actor domain.User, preferences LearningNotificationPreferences) (LearningNotificationState, error) {
	return a.changeAccount(ctx, actor, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, a.schema.names.Replace(`insert into {{preferences}}(account_id,assignments,reviews,lessons)
			values($1,$2,$3,$4) on conflict(account_id) do update set
			assignments=excluded.assignments,reviews=excluded.reviews,lessons=excluded.lessons`),
			actor.ID, preferences.Assignments, preferences.Reviews, preferences.Lessons)
		return err
	})
}

func (a LearningNotificationAccounts) changeAccount(ctx context.Context, actor domain.User, change func(pgx.Tx) error) (LearningNotificationState, error) {
	tx, err := a.store.db.Begin(ctx)
	if err != nil {
		return LearningNotificationState{}, err
	}
	defer tx.Rollback(context.Background())
	var accountID string
	err = tx.QueryRow(ctx, `select id from users where id=$1 and organization_id=$2 for no key update`,
		actor.ID, actor.OrganizationID).Scan(&accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return LearningNotificationState{}, apperr.ErrNotFound
	}
	if err != nil {
		return LearningNotificationState{}, err
	}
	if err := change(tx); err != nil {
		return LearningNotificationState{}, err
	}
	state, err := a.state(ctx, tx, accountID)
	if err != nil {
		return LearningNotificationState{}, err
	}
	return state, tx.Commit(ctx)
}

func (a LearningNotificationAccounts) PruneLinks(ctx context.Context) error {
	_, err := a.store.db.Exec(ctx, a.schema.names.Replace(`with expired as (
		select id from {{requests}}
		where expires_at<statement_timestamp()-interval '1 day'
		order by expires_at limit 1000 for update skip locked
	) delete from {{requests}} where id in (select id from expired)`))
	return err
}

// These entry points also serve callers using Telegram-specific account operations.
func (s *Store) LearningTelegramState(ctx context.Context, actor domain.User) (LearningTelegramState, error) {
	return s.LearningTelegramAccounts().State(ctx, actor)
}

func (s *Store) CreateLearningTelegramLink(ctx context.Context, actor domain.User) (LearningTelegramState, string, error) {
	return s.LearningTelegramAccounts().CreateLink(ctx, actor)
}

func (s *Store) ReserveLearningTelegramLink(ctx context.Context, code string, userID, chatID int64, displayName string) (string, error) {
	return s.LearningTelegramAccounts().ReserveLink(ctx, code, userID, chatID, displayName)
}

func (s *Store) ConfirmLearningTelegramLink(ctx context.Context, actor domain.User, id, sessionToken string) (LearningTelegramState, error) {
	return s.LearningTelegramAccounts().ConfirmLink(ctx, actor, id, sessionToken)
}

func (s *Store) CancelLearningTelegramLink(ctx context.Context, actor domain.User, id string) (LearningTelegramState, error) {
	return s.LearningTelegramAccounts().CancelLink(ctx, actor, id)
}

func (s *Store) DisconnectLearningTelegram(ctx context.Context, actor domain.User) (LearningTelegramState, error) {
	return s.LearningTelegramAccounts().Disconnect(ctx, actor)
}

func (s *Store) SetLearningTelegramPreferences(ctx context.Context, actor domain.User, preferences LearningTelegramPreferences) (LearningTelegramState, error) {
	return s.LearningTelegramAccounts().SetPreferences(ctx, actor, preferences)
}

func (s *Store) PruneLearningTelegramLinks(ctx context.Context) error {
	return s.LearningTelegramAccounts().PruneLinks(ctx)
}

func (s *Store) PruneLearningVKLinks(ctx context.Context) error {
	return s.LearningVKAccounts().PruneLinks(ctx)
}

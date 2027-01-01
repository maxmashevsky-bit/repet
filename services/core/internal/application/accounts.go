package application

import (
	"context"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type sessionRepository interface {
	UserBySessionToken(context.Context, string) (domain.User, error)
	RevokeSession(context.Context, string) error
}

type Sessions struct{ repository sessionRepository }

func NewSessions(repository sessionRepository) Sessions { return Sessions{repository: repository} }

func (s Sessions) Authenticate(ctx context.Context, token string) (domain.User, error) {
	return s.repository.UserBySessionToken(ctx, token)
}

func (s Sessions) Logout(ctx context.Context, token string) error {
	return s.repository.RevokeSession(ctx, token)
}

type profileRepository interface {
	GetUser(context.Context, string) (domain.User, error)
	UpdateProfile(context.Context, domain.User, string, string, string) (domain.User, error)
}

type Profile struct{ repository profileRepository }

func NewProfile(repository profileRepository) Profile { return Profile{repository: repository} }

func (p Profile) Read(ctx context.Context, actor domain.User) (domain.User, error) {
	out, err := p.repository.GetUser(ctx, actor.ID)
	if err != nil {
		return domain.User{}, err
	}
	if out.OrganizationID != actor.OrganizationID {
		return domain.User{}, apperr.ErrNotFound
	}
	return out, nil
}

func (p Profile) Update(ctx context.Context, actor domain.User, name, timezone, locale string) (domain.User, error) {
	return p.repository.UpdateProfile(ctx, actor, name, timezone, locale)
}

type relationshipRepository interface {
	ListRelations(context.Context, domain.User) ([]domain.Relation, error)
	EndRelation(context.Context, domain.User, string) error
}

type Relationships struct{ repository relationshipRepository }

func NewRelationships(repository relationshipRepository) Relationships {
	return Relationships{repository: repository}
}

func (r Relationships) List(ctx context.Context, actor domain.User) ([]domain.Relation, error) {
	return r.repository.ListRelations(ctx, actor)
}

func (r Relationships) End(ctx context.Context, actor domain.User, id string) error {
	if !platform.ValidUUID(id) {
		return apperr.ErrBadRequest
	}
	return r.repository.EndRelation(ctx, actor, id)
}

package store

import (
	"errors"
	"testing"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
)

func TestCalendarRangeBounds(t *testing.T) {
	from := time.Date(2032, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, offset := range []int{0, 100, 100000} {
		if err := domain.ValidateCalendarRange(from, from.Add(93*24*time.Hour), offset); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		from, to time.Time
		offset   int
	}{
		{time.Time{}, from, 0}, {from, time.Time{}, 0}, {from, from, 0},
		{from, from.Add(-time.Second), 0}, {from, from.Add(93*24*time.Hour + time.Nanosecond), 0},
		{from, from.Add(time.Hour), -1}, {from, from.Add(time.Hour), 100001},
	} {
		if err := domain.ValidateCalendarRange(tc.from, tc.to, tc.offset); !errors.Is(err, apperr.ErrBadRequest) {
			t.Fatalf("accepted %+v: %v", tc, err)
		}
	}
}

func TestCalendarRangeRejectsInvalidActorBeforeDatabase(t *testing.T) {
	from := time.Now()
	validID := "00000000-0000-4000-8000-000000000001"
	for _, actor := range []domain.User{
		{}, {ID: validID, OrganizationID: validID, Role: "parent"},
		{ID: "foreign", OrganizationID: validID, Role: domain.RoleAdmin},
		{ID: validID, Role: domain.RoleTutor},
	} {
		if _, err := New(nil).ListCalendarLessons(t.Context(), actor, from, from.Add(time.Hour), 0); !errors.Is(err, apperr.ErrForbidden) {
			t.Fatalf("accepted actor %+v: %v", actor, err)
		}
	}
}

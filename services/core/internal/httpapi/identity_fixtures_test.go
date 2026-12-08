package httpapi

import (
	"net/http"
	"testing"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/store"
)

func fixtureTutor(t *testing.T, st *store.Store, email, displayName, password string) (domain.User, *http.Cookie) {
	t.Helper()
	user, session, err := st.RegisterUser(t.Context(), email, displayName, password, domain.RoleTutor, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	return user, &http.Cookie{Name: store.SessionCookieName, Value: session}
}

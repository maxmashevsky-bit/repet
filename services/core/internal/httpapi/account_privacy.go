package httpapi

import (
	"net/http"
	"time"
)

func (s *Server) exportAccountProfile(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	consents, err := s.store.AccountPolicyConsents(r.Context(), actor)
	if err != nil {
		WriteError(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="repet-profile.json"`)
	WriteJSON(w, http.StatusOK, map[string]any{"profile": actor, "consents": consents})
}

func (s *Server) accountDeletionRequest(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	if r.Method == http.MethodPost {
		var input struct {
			Confirm bool `json:"confirm"`
		}
		if err := decodeJSON(r, &input); err != nil || !input.Confirm {
			WriteError(w, ErrBadRequest)
			return
		}
		if err := s.store.RequestAccountDeletion(r.Context(), actor); err != nil {
			WriteError(w, err)
			return
		}
	}
	requested, err := s.store.AccountDeletionRequestedAt(r.Context(), actor)
	catalogRespond(w, http.StatusOK, map[string]*time.Time{"requested_at": requested}, err)
}

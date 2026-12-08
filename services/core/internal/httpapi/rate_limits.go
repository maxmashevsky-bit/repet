package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/store"
)

func (s *Server) limitAuthenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.cfg.AuthRateLimitsEnabled {
			next.ServeHTTP(w, r)
			return
		}
		actor, err := s.currentUser(r)
		if err != nil {
			WriteError(w, err)
			return
		}
		if !s.limitAssignmentUpload(w, r, actor) {
			return
		}
		key := actor.OrganizationID + ":" + actor.ID
		limits := []store.AuthLimit{{Scope: "product:api", Subject: key, Maximum: s.cfg.RateLimit(config.RateAPI), Window: time.Minute}}
		operation, policy := productRatePolicy(r)
		if policy != "" {
			limits = append(limits, store.AuthLimit{Scope: "product:" + operation, Subject: key, Maximum: s.cfg.RateLimit(policy), Window: time.Minute})
		}
		retry, err := s.authLimits.ConsumeAuthLimits(r.Context(), limits)
		if err != nil {
			WriteError(w, err)
			return
		}
		if retry > 0 {
			s.writeRateLimited(w, operation, retry)
			return
		}
		ctx := context.WithValue(r.Context(), sessionUserKey{}, actor)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func productRatePolicy(r *http.Request) (string, config.RatePolicy) {
	if r.Method != http.MethodPost {
		return "api", ""
	}
	path := r.URL.Path
	if path == "/api/v1/pdf-imports" {
		return "pdf", config.RatePDF
	}
	if relative, chat := strings.CutPrefix(path, "/api/v1/messages/conversations/"); chat {
		_, part, _ := strings.Cut(relative, "/")
		switch part {
		case "":
			return "messages", config.RateMessages
		case "files":
			return "files", config.RateFiles
		}
	}
	if path == "/api/v1/html-lessons" || strings.HasPrefix(path, "/api/v1/html-lessons/") && strings.HasSuffix(path, "/versions") ||
		strings.HasPrefix(path, "/api/v1/family/relations/") && strings.HasSuffix(path, "/payments") {
		return "files", config.RateFiles
	}
	return "api", ""
}

package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/otel/trace"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/identity"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

type Server struct {
	cfg        config.Config
	log        *slog.Logger
	store      *store.Store
	provider   auth.IdentityProvider
	authWork   chan struct{}
	authLimits authRequestLimiter
	loginUser  identity.Login
	telemetry  apiTelemetry
}

func NewServer(cfg config.Config, log *slog.Logger, st *store.Store, provider auth.IdentityProvider) http.Handler {
	return NewTracedServer(cfg, log, st, provider, nil)
}

func NewTracedServer(cfg config.Config, log *slog.Logger, st *store.Store, provider auth.IdentityProvider, tracer trace.Tracer) http.Handler {
	return newServerWithTracer(cfg, log, st, provider, st, tracer)
}

func newServer(cfg config.Config, log *slog.Logger, st *store.Store, provider auth.IdentityProvider, limits authRequestLimiter) http.Handler {
	return newServerWithTracer(cfg, log, st, provider, limits, nil)
}

func newServerWithTracer(cfg config.Config, log *slog.Logger, st *store.Store, provider auth.IdentityProvider, limits authRequestLimiter, tracer trace.Tracer) http.Handler {
	s := &Server{cfg: cfg, log: log, store: st, provider: provider, authWork: make(chan struct{}, 2), authLimits: limits}
	failureLimit := 0
	if cfg.AuthRateLimitsEnabled {
		failureLimit = cfg.RateLimit(config.RateLoginFailures)
	}
	s.loginUser = identity.NewLogin(st, log, failureLimit)
	r := chi.NewRouter()
	r.Use(requestID)
	r.Use(trustedProxyIP(cfg.TrustedProxyCIDRs))
	r.Use(requestLog(log, s.telemetry.observeHTTP, tracer))
	r.Use(SecurityHeaders)
	r.Use(recoverRequest(log))
	r.Use(CORS(cfg.CORSAllowedOrigins))
	r.Use(protectBrowserWrites(cfg.CORSAllowedOrigins))
	r.Use(middleware.Timeout(30 * time.Second))
	r.Use(middleware.AllowContentType("application/json"))
	r.Use(middleware.SetHeader("Cache-Control", "no-store"))
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			limit := cfg.RequestBodyLimitByte
			if r.Method == http.MethodPost && r.URL.Path == "/api/v1/pdf-imports" {
				limit = 7 << 20
			}
			if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/messages/conversations/") && strings.HasSuffix(r.URL.Path, "/files") {
				limit = 6 << 20
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			next.ServeHTTP(w, r)
		})
	})

	r.Get("/healthz", s.health)
	r.Get("/readyz", s.ready)
	r.Get("/metrics", s.metrics)
	r.Post("/api/v1/auth/register", s.register)
	r.Post("/api/v1/auth/login", s.login)
	r.Post("/api/v1/auth/forgot-password", s.forgotPassword)
	r.Post("/api/v1/auth/reset-password", s.resetPassword)
	r.Post("/api/v1/tutor-applications", s.sendTutorApplication)
	s.telegramBridgeRoutes(r)

	r.Group(func(api chi.Router) {
		api.Use(s.authenticate)
		api.Use(s.limitAuthenticated)
		s.catalogRoutes(api)
		s.bankRoutes(api)
		s.studyRoutes(api)
		s.analyticsRoutes(api)
		s.rewardRoutes(api)
		s.reviewRoutes(api)
		s.familyRoutes(api)
		s.htmlLessonRoutes(api)
		s.pdfRoutes(api)
		s.calendarRoutes(api)
		api.Get("/api/v1/tutor-planner", s.tutorPlan)
		api.Put("/api/v1/tutor-planner", s.tutorPlan)
		api.Post("/api/v1/tutor-planner/calendar", s.publishPlanCalendar)
		api.Get("/api/v1/me", s.me)
		api.Post("/api/v1/auth/logout", s.logout)
		api.Get("/api/v1/auth/sessions", s.accountSessions)
		api.Delete("/api/v1/auth/sessions/others", s.revokeAccountSessions)
		api.Delete("/api/v1/auth/sessions/{sessionID}", s.revokeAccountSessions)
		api.Post("/api/v1/auth/verification-email", s.verificationEmail)
		api.Post("/api/v1/auth/verify-email", s.verifyEmail)
		api.Get("/api/v1/account/export-profile", s.exportAccountProfile)
		api.Get("/api/v1/account/deletion-request", s.accountDeletionRequest)
		api.Post("/api/v1/account/deletion-request", s.accountDeletionRequest)
		api.Post("/api/v1/auth/tutor-invitations/accept", s.acceptTutorInvitation)
		api.Get("/api/v1/dashboard", s.dashboard)
		api.Get("/api/v1/tutor-applications", s.listTutorApplications)
		api.Patch("/api/v1/tutor-applications/{applicationID}", s.updateTutorApplicationStatus)
		api.Get("/api/v1/profile", s.me)
		api.Post("/api/v1/profile", s.updateProfile)
		api.Get("/api/v1/teaching-preferences", s.teachingPreferences)
		api.Put("/api/v1/teaching-preferences", s.teachingPreferences)
		api.Post("/api/v1/invitations", s.createInvitation)
		api.Post("/api/v1/invitations/{token}/accept", s.acceptInvitation)
		api.Get("/api/v1/relations", s.listRelations)
		api.Post("/api/v1/lessons", s.createLesson)
		api.Get("/api/v1/lessons", s.listLessons)
		api.Get("/api/v1/lessons/{lessonID}", s.getLesson)
		api.Get("/api/v1/messages/conversations", s.listConversations)
		api.Get("/api/v1/messages/conversations/{conversationID}", s.listMessages)
		api.Post("/api/v1/messages/conversations/{conversationID}", s.sendMessage)
		api.Post("/api/v1/messages/conversations/{conversationID}/read", s.markMessagesRead)
		api.Post("/api/v1/messages/conversations/{conversationID}/files", s.uploadChatFile)
		api.Get("/api/v1/messages/conversations/{conversationID}/files/{fileID}", s.downloadChatFile)
		api.Delete("/api/v1/messages/conversations/{conversationID}/files/{fileID}", s.deleteChatFile)
		api.Get("/api/v1/messages/conversations/{conversationID}/references", s.listChatReferences)
		api.Get("/api/v1/messages/conversations/{conversationID}/assignments/{assignmentID}", s.chatAssignment)
		api.Get("/api/v1/assignments", s.listAssignments)
		api.Post("/api/v1/assignments", s.createAssignment)
		s.materialAssignmentRoutes(api)
		api.Post("/api/v1/assignments/{assignmentID}/submit", s.submitAssignment)
		api.Post("/api/v1/assignments/{assignmentID}/grade", s.gradeAssignment)
		api.Get("/api/v1/notifications", s.listNotifications)
		api.Post("/api/v1/notifications/{notificationID}/read", s.markNotificationRead)
		api.Post("/api/v1/notifications/mark-all-read", s.markAllNotificationsRead)
	})
	return r
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		WriteError(w, ErrInternal)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
		Password    string `json:"password"`
		AcceptTerms bool   `json:"accept_terms"`
	}
	if err := decodeJSON(r, &req); err != nil || !req.AcceptTerms {
		WriteError(w, ErrBadRequest)
		return
	}
	release, allowed := s.beginAuth(w, r, "register", req.Email)
	if !allowed {
		return
	}
	defer release()
	user, token, err := s.store.RegisterStudentWithConsent(r.Context(), req.Email, req.DisplayName, req.Password, r.UserAgent(), r.RemoteAddr)
	if err != nil {
		WriteError(w, err)
		return
	}
	s.setSessionCookie(w, token)
	user.EmailVerificationRequired = s.cfg.RequireEmailVerification
	sent := false
	if s.cfg.RequireEmailVerification {
		sent = s.deliverVerification(r, user) == nil
	}
	WriteJSON(w, http.StatusCreated, map[string]any{"user": user, "verification_email_sent": sent})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, ErrBadRequest)
		return
	}
	release, allowed := s.beginAuth(w, r, "login", req.Email)
	if !allowed {
		return
	}
	defer release()
	result, err := s.loginUser.Run(r.Context(), req.Email, req.Password, r.UserAgent(), r.RemoteAddr)
	if err != nil {
		WriteError(w, err)
		return
	}
	if result.RetryAfter > 0 {
		s.writeRateLimited(w, "login", result.RetryAfter)
		return
	}
	s.setSessionCookie(w, result.Session)
	result.User.EmailVerificationRequired = s.cfg.RequireEmailVerification
	WriteJSON(w, http.StatusOK, map[string]domain.User{"user": result.User})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(store.SessionCookieName); err == nil {
		if err := s.store.RevokeSession(r.Context(), cookie.Value); err != nil {
			WriteError(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     store.SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, ErrBadRequest)
		return
	}
	release, allowed := s.beginAuth(w, r, "forgot-password", req.Email)
	if !allowed {
		return
	}
	defer release()
	token, email, err := s.store.IssuePasswordReset(r.Context(), req.Email)
	if err != nil {
		WriteError(w, err)
		return
	}
	if token != "" {
		err := sendResetEmail(r.Context(), s.cfg, email, token)
		s.telemetry.observeEmail(err)
		if err != nil {
			s.log.Warn("password reset email delivery failed")
		}
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": "if_account_exists_email_will_be_sent"})
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, ErrBadRequest)
		return
	}
	release, allowed := s.beginAuth(w, r, "reset-password", req.Token)
	if !allowed {
		return
	}
	defer release()
	if err := s.store.ResetPassword(r.Context(), req.Token, req.Password); err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": "password_updated"})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, user)
}

func (s *Server) updateProfile(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var req struct {
		DisplayName string `json:"display_name"`
		Timezone    string `json:"timezone"`
		Locale      string `json:"locale"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, err)
		return
	}
	updated, err := s.store.UpdateProfile(r.Context(), user, req.DisplayName, req.Timezone, req.Locale)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, updated)
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	relations, err := s.store.ListRelations(r.Context(), user)
	if err != nil {
		WriteError(w, err)
		return
	}
	lessons, err := s.store.ListLessons(r.Context(), user)
	if err != nil {
		WriteError(w, err)
		return
	}
	assignments, err := s.store.ListAssignments(r.Context(), user)
	if err != nil {
		WriteError(w, err)
		return
	}
	conversations, err := s.store.ListConversations(r.Context(), user)
	if err != nil {
		WriteError(w, err)
		return
	}
	notifications, err := s.store.ListNotifications(r.Context(), user)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, dashboardResponse{
		User:          user,
		Relations:     relations,
		Lessons:       lessons,
		Assignments:   assignments,
		Conversations: conversations,
		Notifications: notifications,
	})
}

func (s *Server) createInvitation(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var req struct {
		StudentEmail string `json:"student_email"`
		StudentName  string `json:"student_name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, err)
		return
	}
	inv, token, err := s.store.CreateInvitation(r.Context(), user, req.StudentEmail, req.StudentName)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, map[string]any{
		"invitation": inv,
		"token":      token,
		"accept_url": "/invite/" + token,
	})
}

func (s *Server) acceptInvitation(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	rel, err := s.store.AcceptInvitation(r.Context(), user, chi.URLParam(r, "token"))
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, rel)
}

func (s *Server) listRelations(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	relations, err := s.store.ListRelations(r.Context(), user)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"relations": relations})
}

func (s *Server) createLesson(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var req struct {
		RelationID string    `json:"relation_id"`
		Title      string    `json:"title"`
		StartsAt   time.Time `json:"starts_at"`
		EndsAt     time.Time `json:"ends_at"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, err)
		return
	}
	lesson, err := s.store.CreateLesson(r.Context(), user, req.RelationID, req.Title, req.StartsAt, req.EndsAt)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, lesson)
}

func (s *Server) listLessons(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	lessons, err := s.store.ListLessonsPage(r.Context(), user, offset)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"lessons": lessons})
}

func (s *Server) getLesson(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	lesson, err := s.store.GetLessonForActor(r.Context(), user, chi.URLParam(r, "lessonID"))
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, lesson)
}

func (s *Server) listConversations(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	items, err := s.store.ListConversations(r.Context(), user)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string][]domain.Conversation{"conversations": items})
}

func (s *Server) listMessages(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	items, err := s.store.ListMessages(r.Context(), user, chi.URLParam(r, "conversationID"), offset)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string][]domain.Message{"messages": items})
}

func (s *Server) sendMessage(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var req domain.MessageInput
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, err)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		key, err = platform.NewUUID()
		if err != nil {
			WriteError(w, err)
			return
		}
	}
	msg, err := s.store.SendChatMessage(r.Context(), user, chi.URLParam(r, "conversationID"), req, key)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, msg)
}

func (s *Server) listAssignments(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	query := r.URL.Query()
	for key, values := range query {
		if (key != "filter" && key != "q" && key != "offset") || len(values) != 1 {
			WriteError(w, ErrBadRequest)
			return
		}
	}
	page, err := s.store.SearchAssignments(r.Context(), user, offset, query.Get("filter"), query.Get("q"))
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, page)
}

func (s *Server) createAssignment(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var req struct {
		StudentID string    `json:"student_id"`
		Title     string    `json:"title"`
		Subject   string    `json:"subject"`
		Topic     string    `json:"topic"`
		Body      string    `json:"body"`
		DueAt     time.Time `json:"due_at"`
		MaxScore  int       `json:"max_score"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, err)
		return
	}
	item, err := s.store.CreateAssignment(r.Context(), user, req.StudentID, req.Title, req.Subject, req.Topic, req.Body, req.DueAt, req.MaxScore)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, item)
}

func (s *Server) submitAssignment(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var req struct {
		Answer                     string `json:"answer"`
		ExpectedSubmissionRevision *int64 `json:"expected_submission_revision"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, err)
		return
	}
	if req.ExpectedSubmissionRevision == nil {
		WriteError(w, ErrBadRequest)
		return
	}
	item, err := s.store.SubmitAssignmentAtRevision(r.Context(), user, chi.URLParam(r, "assignmentID"), req.Answer, *req.ExpectedSubmissionRevision)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, item)
}

func (s *Server) gradeAssignment(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var req struct {
		Score                      *int   `json:"score"`
		Feedback                   string `json:"feedback"`
		Revision                   bool   `json:"revision"`
		ExpectedSubmissionRevision *int64 `json:"expected_submission_revision"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, err)
		return
	}
	if req.Score == nil || req.ExpectedSubmissionRevision == nil || *req.ExpectedSubmissionRevision <= 0 {
		WriteError(w, ErrBadRequest)
		return
	}
	item, err := s.store.GradeAssignmentAtRevision(r.Context(), user, chi.URLParam(r, "assignmentID"), *req.Score, req.Feedback, req.Revision, *req.ExpectedSubmissionRevision)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, item)
}

func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	items, err := s.store.ListNotificationsPage(r.Context(), user, offset)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string][]domain.Notification{"notifications": items})
}

func (s *Server) markNotificationRead(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	if err := s.store.MarkNotificationRead(r.Context(), user, chi.URLParam(r, "notificationID")); err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) markAllNotificationsRead(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	if err := s.store.MarkAllNotificationsRead(r.Context(), user); err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type sessionUserKey struct{}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(store.SessionCookieName); err == nil {
			user, err := s.store.UserBySessionToken(r.Context(), cookie.Value)
			if err == nil {
				if !s.verificationAllowed(w, r, user) {
					return
				}
				user.EmailVerificationRequired = s.cfg.RequireEmailVerification
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionUserKey{}, user)))
				return
			}
		}
		p, err := s.provider.Authenticate(r)
		if err != nil {
			s.log.Info("authentication failed", "request_id", middleware.GetReqID(r.Context()))
			WriteError(w, ErrUnauthorized)
			return
		}
		if s.cfg.RequireEmailVerification {
			user, err := s.store.GetUser(r.Context(), p.UserID)
			if err != nil {
				WriteError(w, ErrUnauthorized)
				return
			}
			if !s.verificationAllowed(w, r, user) {
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
	})
}

func (s *Server) currentUser(r *http.Request) (domain.User, error) {
	if user, ok := r.Context().Value(sessionUserKey{}).(domain.User); ok {
		return user, nil
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		return domain.User{}, ErrUnauthorized
	}
	user, err := s.store.EnsureUser(r.Context(), principal)
	user.EmailVerificationRequired = s.cfg.RequireEmailVerification
	return user, err
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     store.SessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   14 * 24 * 60 * 60,
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

type dashboardResponse struct {
	User          domain.User           `json:"user"`
	Relations     []domain.Relation     `json:"relations"`
	Lessons       []domain.Lesson       `json:"lessons"`
	Assignments   []domain.Assignment   `json:"assignments"`
	Conversations []domain.Conversation `json:"conversations"`
	Notifications []domain.Notification `json:"notifications"`
}

func decodeJSON(r *http.Request, target any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return ErrBadRequest
	}
	if dec.More() {
		return ErrBadRequest
	}
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return ErrBadRequest
	} else if err != io.EOF {
		return ErrBadRequest
	}
	return nil
}

func pageOffset(r *http.Request) (int, error) {
	value := r.URL.Query().Get("offset")
	if value == "" {
		return 0, nil
	}
	offset, err := strconv.Atoi(value)
	if err != nil || offset < 0 || offset > 100000 {
		return 0, ErrBadRequest
	}
	return offset, nil
}

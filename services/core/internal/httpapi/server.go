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

	"tutor-platform/services/core/internal/application"
	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/identity"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

type Server struct {
	cfg           config.Config
	log           *slog.Logger
	store         *store.Store
	provider      auth.IdentityProvider
	authWork      map[string]chan struct{}
	authLimits    authRequestLimiter
	loginUser     identity.Login
	inviteStudent identity.StudentInvitation
	telemetry     apiTelemetry
	messaging     application.Messaging
	homework      application.Homework
	lessons       application.Lessons
	billing       application.Billing
	family        application.Family
	notifications application.Notifications
	messagesView  application.MessagesPage
	sessions      application.Sessions
	profile       application.Profile
	relationships application.Relationships
	schedule      application.Schedule
}

func NewServer(cfg config.Config, log *slog.Logger, st *store.Store, provider auth.IdentityProvider) http.Handler {
	return NewTracedServer(cfg, log, st, provider, nil)
}

func NewTracedServer(cfg config.Config, log *slog.Logger, st *store.Store, provider auth.IdentityProvider, tracer trace.Tracer) http.Handler {
	return newServerWithTracer(cfg, log, st, provider, st, tracer)
}

func newProductServer(cfg config.Config, log *slog.Logger, st *store.Store, limits authRequestLimiter) *Server {
	return &Server{
		cfg: cfg, log: log, store: st, authLimits: limits,
		inviteStudent: identity.NewStudentInvitation(st),
		messaging:     application.NewMessaging(st), homework: application.NewHomework(st),
		lessons: application.NewLessons(st), billing: application.NewBilling(st),
		family: application.NewFamily(st), notifications: application.NewNotifications(st),
		messagesView: application.NewMessagesPage(st, st),
		sessions:     application.NewSessions(st), profile: application.NewProfile(st), relationships: application.NewRelationships(st),
		schedule: application.NewSchedule(st),
	}
}

func newServerWithTracer(cfg config.Config, log *slog.Logger, st *store.Store, provider auth.IdentityProvider, limits authRequestLimiter, tracer trace.Tracer) http.Handler {
	s := newProductServer(cfg, log, st, limits)
	s.provider, s.authWork = provider, newAuthWork()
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
	r.Use(func(next http.Handler) http.Handler {
		jsonOnly := middleware.AllowContentType("application/json")(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if multipartAssignment(r) {
				next.ServeHTTP(w, r)
				return
			}
			jsonOnly.ServeHTTP(w, r)
		})
	})
	r.Use(middleware.SetHeader("Cache-Control", "no-store"))
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			limit := cfg.RequestBodyLimitByte
			if assignmentUploadPayloadLimit(r) > limit {
				limit = assignmentUploadPayloadLimit(r)
			}
			if multipartAssignment(r) {
				limit = store.AssignmentFilesMaxBytes + assignmentUploadPayloadLimit(r) + (64 << 10)
			}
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
	r.Post("/api/v1/auth/register", s.registerAccount)
	r.Post("/api/v1/auth/login", s.loginAccount)
	r.Post("/api/v1/auth/forgot-password", s.requestPasswordReset)
	r.Post("/api/v1/auth/reset-password", s.resetPassword)
	r.Get("/api/v1/tutor-applications/notice", s.tutorApplicationNotice)
	r.Post("/api/v1/tutor-applications", s.sendTutorApplication)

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
		s.learningTelegramRoutes(api)
		s.learningVKRoutes(api)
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
		s.mfaRoutes(api)
		api.Get("/api/v1/account/export-profile", s.exportAccountProfile)
		api.Get("/api/v1/account/deletion-request", s.accountDeletionRequest)
		api.Post("/api/v1/account/deletion-request", s.accountDeletionRequest)
		api.Post("/api/v1/auth/tutor-invitations/accept", s.acceptTutorInvitation)
		api.Get("/api/v1/dashboard", s.dashboard)
		api.Get("/api/v1/tutor-applications", s.listTutorApplications)
		api.Patch("/api/v1/tutor-applications/{applicationID}", s.updateTutorApplicationStatus)
		api.Post("/api/v1/profile", s.updateProfile)
		api.Get("/api/v1/teaching-preferences", s.teachingPreferences)
		api.Put("/api/v1/teaching-preferences", s.teachingPreferences)
		api.Post("/api/v1/invitations", s.createInvitation)
		api.Post("/api/v1/invitations/{token}/accept", s.acceptInvitation)
		api.Get("/api/v1/relations", s.listRelations)
		api.Post("/api/v1/relations/{relationID}/end", s.endRelation)
		api.Post("/api/v1/lessons", s.createLesson)
		api.Get("/api/v1/pages/messages", s.messagesPage)
		api.Get("/api/v1/messages/conversations", s.listConversations)
		api.Get("/api/v1/messages/guardian-contacts", s.guardianChatContacts)
		api.Post("/api/v1/messages/guardian-contacts/{grantID}", s.startGuardianChat)
		api.Get("/api/v1/messages/conversations/{conversationID}", s.listMessages)
		api.Post("/api/v1/messages/conversations/{conversationID}", s.sendMessage)
		api.Post("/api/v1/messages/conversations/{conversationID}/read", s.markMessagesRead)
		api.Post("/api/v1/messages/conversations/{conversationID}/files", s.uploadChatFile)
		api.Get("/api/v1/messages/conversations/{conversationID}/files/{fileID}", s.downloadChatFile)
		api.Delete("/api/v1/messages/conversations/{conversationID}/files/{fileID}", s.deleteChatFile)
		api.Get("/api/v1/messages/conversations/{conversationID}/context", s.chatContext)
		api.Post("/api/v1/messages/conversations/{conversationID}/search", s.searchChat)
		api.Patch("/api/v1/messages/conversations/{conversationID}/preferences", s.setChatMuted)
		api.Get("/api/v1/messages/conversations/{conversationID}/references", s.listChatReferences)
		api.Get("/api/v1/messages/conversations/{conversationID}/assignments/{assignmentID}", s.chatAssignment)
		api.Get("/api/v1/assignments", s.listAssignments)
		api.Post("/api/v1/assignments", s.createAssignment)
		s.materialAssignmentRoutes(api)
		s.fileHomeworkRoutes(api)
		api.Post("/api/v1/assignments/{assignmentID}/submit", s.submitAssignment)
		api.Get("/api/v1/assignments/{assignmentID}/files/{fileID}", s.downloadAssignmentFile)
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
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if s.store == nil || s.store.Ping(ctx) != nil {
		WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
		return
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(store.SessionCookieName); err == nil {
		if err := s.sessions.Logout(r.Context(), cookie.Value); err != nil {
			WriteError(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Validate rejects insecure cookies in production. Local HTTP uses the configured value.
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

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"` // #nosec G117 -- This struct only decodes password reset input.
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
	profile, err := s.profile.Read(r.Context(), user)
	if err != nil {
		WriteError(w, err)
		return
	}
	// Profile reads do not own session or MFA attributes.
	user.DisplayName, user.Timezone, user.Locale = profile.DisplayName, profile.Timezone, profile.Locale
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
	updated, err := s.profile.Update(r.Context(), user, req.DisplayName, req.Timezone, req.Locale)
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
	query := r.URL.Query()
	include := make(map[string]bool)
	if values, ok := query["include"]; ok {
		if len(values) != 1 {
			WriteError(w, ErrBadRequest)
			return
		}
		for _, field := range strings.Split(values[0], ",") {
			switch field {
			case "relations", "lessons", "assignments", "assignment_summary", "conversations", "conversation_list_version", "notifications", "notification_summary":
				include[field] = true
			default:
				WriteError(w, ErrBadRequest)
				return
			}
		}
	}
	response := dashboardResponse{User: user}
	rosterVersions, conditionalRoster := query["roster_version"]
	if include["conversation_list_version"] {
		if conditionalRoster || !include["conversations"] || !include["notification_summary"] {
			WriteError(w, ErrBadRequest)
			return
		}
		chat, err := s.store.ChatUpdates(r.Context(), user, "", "", store.MessagePageQuery{})
		if err != nil {
			WriteError(w, err)
			return
		}
		response.ConversationListVersion = chat.ListVersion
		response.Conversations = chat.Conversations
		response.NotificationSummary = &chat.NotificationSummary
	}
	if conditionalRoster {
		if len(rosterVersions) != 1 || len(rosterVersions[0]) != 0 && len(rosterVersions[0]) != 32 ||
			!include["relations"] || !include["conversations"] {
			WriteError(w, ErrBadRequest)
			return
		}
		roster, err := s.store.DashboardRosterUpdates(r.Context(), user, rosterVersions[0])
		if err != nil {
			WriteError(w, err)
			return
		}
		response.RosterVersion = roster.Version
		response.Relations = roster.Relations
		response.Conversations = roster.Conversations
	}
	if !conditionalRoster && (len(include) == 0 || include["relations"]) {
		items, err := s.relationships.List(r.Context(), user)
		if err != nil {
			WriteError(w, err)
			return
		}
		response.Relations = &items
	}
	if len(include) == 0 || include["lessons"] {
		items, err := s.store.ListLessons(r.Context(), user)
		if err != nil {
			WriteError(w, err)
			return
		}
		response.Lessons = &items
	}
	if len(include) == 0 || include["assignments"] {
		items, err := s.store.ListAssignments(r.Context(), user)
		if err != nil {
			WriteError(w, err)
			return
		}
		response.Assignments = &items
	}
	if include["assignment_summary"] {
		summary, err := s.store.DashboardAssignments(r.Context(), user)
		if err != nil {
			WriteError(w, err)
			return
		}
		response.AssignmentSummary = &summary
	}
	if !conditionalRoster && response.Conversations == nil && (len(include) == 0 || include["conversations"]) {
		items, err := s.store.ListConversations(r.Context(), user)
		if err != nil {
			WriteError(w, err)
			return
		}
		response.Conversations = &items
	}
	if len(include) == 0 || include["notifications"] {
		items, err := s.notifications.List(r.Context(), user, 0)
		if err != nil {
			WriteError(w, err)
			return
		}
		response.Notifications = &items
	}
	if include["notification_summary"] && response.NotificationSummary == nil {
		summary, err := s.notifications.Summary(r.Context(), user)
		if err != nil {
			WriteError(w, err)
			return
		}
		response.NotificationSummary = &summary
	}
	WriteJSON(w, http.StatusOK, response)
}

func (s *Server) createInvitation(w http.ResponseWriter, r *http.Request) {
	s.createStudentInvitation(w, r, "")
}

func (s *Server) createStudentInvitation(w http.ResponseWriter, r *http.Request, requestID string) {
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
	var retryToken string
	if requestID != "" {
		retryToken = s.telegramInvitationToken(user, requestID)
	}
	inv, token, err := s.inviteStudent.Run(r.Context(), user, req.StudentEmail, req.StudentName, requestID, retryToken)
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
	relations, err := s.relationships.List(r.Context(), user)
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
	lesson, err := s.schedule.Book(r.Context(), user, req.RelationID, req.Title, req.StartsAt, req.EndsAt)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, lesson)
}

func (s *Server) listConversations(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	query := r.URL.Query()
	if versions, conditional := query["list_version"]; conditional {
		if len(versions) != 1 || len(versions[0]) != 0 && len(versions[0]) != 32 {
			WriteError(w, ErrBadRequest)
			return
		}
		var conversationID string
		var page store.MessagePageQuery
		for field, values := range query {
			switch field {
			case "list_version":
			case "conversation_id":
				if len(values) != 1 || !platform.ValidUUID(values[0]) {
					WriteError(w, ErrBadRequest)
					return
				}
				conversationID = values[0]
			case "after_sequence":
				if len(values) != 1 {
					WriteError(w, ErrBadRequest)
					return
				}
				sequence, err := strconv.ParseInt(values[0], 10, 64)
				if err != nil || sequence < 0 || !query.Has("conversation_id") {
					WriteError(w, ErrBadRequest)
					return
				}
				page.AfterSequence = &sequence
			default:
				WriteError(w, ErrBadRequest)
				return
			}
		}
		updates, err := s.store.ChatUpdates(r.Context(), user, versions[0], conversationID, page)
		catalogRespond(w, http.StatusOK, updates, err)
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
	page, err := messagePageQuery(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	items, err := s.store.ListConversationMessages(r.Context(), user, chi.URLParam(r, "conversationID"), page)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, items)
}

func messagePageQuery(r *http.Request) (store.MessagePageQuery, error) {
	query := r.URL.Query()
	var page store.MessagePageQuery
	if len(query) > 1 {
		return page, ErrBadRequest
	}
	for field, values := range query {
		if len(values) != 1 || values[0] == "" {
			return page, ErrBadRequest
		}
		switch field {
		case "offset":
			offset, err := pageOffset(r)
			page.Offset = offset
			return page, err
		case "after_sequence", "before_sequence", "through_sequence":
			sequence, err := strconv.ParseInt(values[0], 10, 64)
			if err != nil || sequence < 0 || field != "after_sequence" && sequence == 0 {
				return page, ErrBadRequest
			}
			switch field {
			case "after_sequence":
				page.AfterSequence = &sequence
			case "before_sequence":
				page.BeforeSequence = &sequence
			case "through_sequence":
				page.ThroughSequence = &sequence
			}
		default:
			return page, ErrBadRequest
		}
	}
	return page, nil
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
	msg, err := s.messaging.Send(r.Context(), user, chi.URLParam(r, "conversationID"), req, r.Header.Get("Idempotency-Key"))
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
		if (key != "filter" && key != "q" && key != "offset" && key != "view") || len(values) != 1 {
			WriteError(w, ErrBadRequest)
			return
		}
	}
	if query.Has("view") {
		if query.Get("view") != "cards" {
			WriteError(w, ErrBadRequest)
			return
		}
		page, err := s.store.SearchAssignmentCards(r.Context(), user, offset, query.Get("filter"), query.Get("q"))
		catalogRespond(w, http.StatusOK, page, err)
		return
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
		LessonID  string    `json:"source_lesson_id"`
		StudentID string    `json:"student_id"`
		Title     string    `json:"title"`
		Subject   string    `json:"subject"`
		Topic     string    `json:"topic"`
		Body      string    `json:"body"`
		DueAt     time.Time `json:"due_at"`
		MaxScore  int       `json:"max_score"`
	}
	files, err := decodeAssignmentRequest(r, &req)
	if err != nil {
		WriteError(w, err)
		return
	}
	item, err := s.store.CreateLessonAssignment(r.Context(), user, req.LessonID, req.StudentID, req.Title, req.Subject, req.Topic, req.Body, req.DueAt, req.MaxScore, files...)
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
	files, err := decodeAssignmentRequest(r, &req)
	if err != nil {
		WriteError(w, err)
		return
	}
	if req.ExpectedSubmissionRevision == nil {
		WriteError(w, ErrBadRequest)
		return
	}
	item, err := s.store.SubmitAssignmentAtRevision(r.Context(), user, chi.URLParam(r, "assignmentID"), req.Answer, *req.ExpectedSubmissionRevision, files...)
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
	items, err := s.notifications.List(r.Context(), user, offset)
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
	if err := s.notifications.MarkRead(r.Context(), user, chi.URLParam(r, "notificationID")); err != nil {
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
	if err := s.notifications.MarkAllRead(r.Context(), user); err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type sessionUserKey struct{}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(store.SessionCookieName); err == nil {
			user, err := s.sessions.Authenticate(r.Context(), cookie.Value)
			if err == nil {
				if !s.verificationAllowed(w, r, user) || !s.mfaAllowed(w, r, &user) {
					return
				}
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
		if s.cfg.RequirePrivilegedMFA && p.Role.Privileged() {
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
	s.setAuthFlags(&user)
	return user, err
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Validate rejects insecure cookies in production. Local HTTP uses the configured value.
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
	ConversationListVersion string                       `json:"conversation_list_version,omitempty"`
	NotificationSummary     *domain.NotificationSummary  `json:"notification_summary,omitempty"`
	RosterVersion           string                       `json:"roster_version,omitempty"`
	AssignmentSummary       *domain.DashboardAssignments `json:"assignment_summary,omitempty"`
	User                    domain.User                  `json:"user"`
	Relations               *[]domain.Relation           `json:"relations,omitempty"`
	Lessons                 *[]domain.Lesson             `json:"lessons,omitempty"`
	Assignments             *[]domain.Assignment         `json:"assignments,omitempty"`
	Conversations           *[]domain.Conversation       `json:"conversations,omitempty"`
	Notifications           *[]domain.Notification       `json:"notifications,omitempty"`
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

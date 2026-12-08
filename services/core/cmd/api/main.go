package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/httpapi"
	"tutor-platform/services/core/internal/objectstorage"
	"tutor-platform/services/core/internal/pdfextract"
	"tutor-platform/services/core/internal/store"
	"tutor-platform/services/core/internal/telegram"
	"tutor-platform/services/core/internal/vk"
)

func main() {
	migrateOnly := flag.Bool("migrate-only", false, "apply migrations and exit")
	issueTutorInvite := flag.String("issue-tutor-invite", "", "issue a tutor invitation for this email and print its private link")
	diagnosticsAddr := flag.String("diagnostics-addr", "", "serve local Go profiles on this loopback address")
	profileContention := flag.Bool("profile-contention", false, "enable mutex and block sampling on the diagnostics listener")
	flag.Parse()
	issueRequested := false
	flag.Visit(func(f *flag.Flag) { issueRequested = issueRequested || f.Name == "issue-tutor-invite" })
	if flag.NArg() != 0 || issueRequested && (*migrateOnly || strings.TrimSpace(*issueTutorInvite) == "") {
		flag.Usage()
		os.Exit(2)
	}

	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)
	diagnostics, err := diagnosticsServer(*diagnosticsAddr)
	if err != nil || (*profileContention && diagnostics == nil) {
		log.Error("invalid Go diagnostics configuration")
		os.Exit(2)
	}
	cfg, err := config.Load()
	if err != nil {
		log.Error("configuration failed", "error", err)
		os.Exit(1)
	}
	if issueRequested && !cfg.RequireEmailVerification {
		log.Error("issuing tutor invitations requires email verification")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dbConfig, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		log.Error("invalid database connection configuration")
		os.Exit(1)
	}
	if cfg.DatabasePassword != "" {
		dbConfig.ConnConfig.Password = cfg.DatabasePassword
	}
	db, err := pgxpool.NewWithConfig(ctx, dbConfig)
	if err != nil {
		log.Error("database pool failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	st := store.New(db)
	if issueRequested {
		token, err := st.IssueTutorInvite(ctx, *issueTutorInvite)
		if err != nil {
			log.Error("tutor invitation issuance failed", "error", err)
			os.Exit(1)
		}
		fmt.Println(strings.TrimRight(cfg.AppPublicURL, "/") + "/tutor-invite#token=" + token)
		return
	}

	migrationsDir := filepath.Join("migrations")
	if err := prepareDatabase(ctx, db, migrationsDir, cfg.DatabaseMigrationsExternal || cfg.AppEnv == "production", *migrateOnly); err != nil {
		log.Error("database preparation failed", "error", err)
		os.Exit(1)
	}
	if *migrateOnly {
		log.Info("migrations applied")
		return
	}

	if cfg.PDFExtractorURL != "" {
		objects, err := objectstorage.NewFilesystem(cfg.ObjectStoragePath)
		if err != nil {
			log.Error("private storage initialization failed", "error", err)
			os.Exit(1)
		}
		defer objects.Close()
		extractor, err := pdfextract.NewClient(cfg.PDFExtractorURL)
		if err != nil {
			log.Error("PDF extractor configuration failed", "error", err)
			os.Exit(1)
		}
		st = store.NewWithPDF(db, objects, extractor)
		done := make(chan struct{})
		go func() { defer close(done); st.RunPDFQueue(ctx, log) }()
		defer func() { stop(); <-done }()
	}
	if cfg.TutorApplicationTelegramToken != "" {
		done := make(chan struct{})
		go func() {
			defer close(done)
			runApplicationTelegram(ctx, cfg, st, log)
		}()
		defer func() { stop(); <-done }()
	}
	var telegramSender store.LearningTelegramSender
	if cfg.LearningTelegram.Enabled() {
		telegramSender = telegram.NewLearningBotClient(cfg.LearningTelegram.BotToken, cfg.LearningTelegram.BotAPIURL, nil)
	}
	var vkSender store.LearningVKSender
	if cfg.LearningVK.Enabled() {
		vkSender = vk.NewLearningBotClient(cfg.LearningVK.GroupID, cfg.LearningVK.BotToken, cfg.LearningVK.BotAPIURL, nil)
	}
	learningNotificationsDone := make(chan struct{})
	go func() {
		defer close(learningNotificationsDone)
		st.RunLearningNotifications(ctx, log, telegramSender, vkSender, strings.TrimRight(cfg.AppPublicURL, "/"),
			cfg.LearningTelegram.AssignmentLead, cfg.LearningTelegram.LessonLead)
	}()
	defer func() { stop(); <-learningNotificationsDone }()
	remindersDone := make(chan struct{})
	go func() {
		defer close(remindersDone)
		st.RunLessonReminders(ctx, log)
	}()
	defer func() { stop(); <-remindersDone }()
	cleanupDone := make(chan struct{})
	go func() {
		defer close(cleanupDone)
		st.RunAuthCleanup(ctx, log)
	}()
	defer func() { stop(); <-cleanupDone }()
	chatFileRemovalsDone := make(chan struct{})
	go func() {
		defer close(chatFileRemovalsDone)
		st.RunChatFileRemovals(ctx, log)
	}()
	defer func() { stop(); <-chatFileRemovalsDone }()
	authEmailDone := make(chan struct{})
	go func() {
		defer close(authEmailDone)
		httpapi.RunAuthEmailQueue(ctx, cfg, st, log)
	}()
	defer func() { stop(); <-authEmailDone }()
	provider := auth.DevProvider{Enabled: cfg.DevAuthEnabled}
	var tracer trace.Tracer
	if endpoint := os.Getenv("REPET_OTLP_TRACES_URL"); endpoint != "" {
		tracing, err := startTracing(ctx, endpoint, log)
		if err != nil {
			log.Error("tracing configuration failed", "error", err)
			os.Exit(1)
		}
		tracer = tracing.Tracer("repet/httpapi")
		defer func() {
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := tracing.Shutdown(flushCtx); err != nil {
				log.Warn("OTLP trace shutdown failed")
			}
		}()
	}
	handler := httpapi.NewTracedServer(cfg, log, st, provider, tracer)
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	preview := &http.Server{Addr: cfg.HTMLPreviewAddr, Handler: httpapi.NewHTMLPreviewServer(cfg, st), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	var botInternal *http.Server
	if cfg.BotInternalEnabled() {
		botInternal = &http.Server{
			Addr:              cfg.BotInternalAddr,
			Handler:           httpapi.NewBotInternalServer(cfg, log, st),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		defer botInternal.Close()
		go func() {
			if err := botInternal.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Error("private bot listener failed", "error", err)
				stop()
			}
		}()
	}
	if diagnostics != nil {
		if *profileContention {
			runtime.SetMutexProfileFraction(10)
			runtime.SetBlockProfileRate(1_000_000)
		}
		defer diagnostics.Close()
		go func() {
			if err := diagnostics.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Error("Go diagnostics listener failed")
				stop()
			}
		}()
	}
	if cfg.HTMLPreviewAddr != "" {
		go func() {
			if err := preview.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Error("HTML preview server failed", "error", err)
				stop()
			}
		}()
	}

	go func() {
		log.Info("http server starting", "addr", cfg.HTTPAddr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("http server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
	if cfg.HTMLPreviewAddr != "" {
		if err := preview.Shutdown(shutdownCtx); err != nil {
			log.Error("HTML preview shutdown failed", "error", err)
		}
	}
	if botInternal != nil {
		if err := botInternal.Shutdown(shutdownCtx); err != nil {
			log.Error("private bot listener shutdown failed", "error", err)
		}
	}
	log.Info("http server stopped")
}

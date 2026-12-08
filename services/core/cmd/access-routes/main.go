// Command access-routes prints the mounted HTTP routes for security review.
package main

import (
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"sort"

	"github.com/go-chi/chi/v5"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/httpapi"
)

func main() {
	cfg := config.Config{
		TutorApplicationOwnerEmail: "inventory@example.test", TelegramBridgeChatID: 1, TelegramBridgeSecret: "inventory-only",
		LearningTelegram: config.LearningTelegramConfig{Username: "RepetInventoryBot", UseBridge: true},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	rows := []string{"html-preview\tGET\t" + httpapi.HTMLPreviewPath + "{token}"}
	listeners := []struct {
		name    string
		handler http.Handler
	}{
		{"core", httpapi.NewServer(cfg, logger, nil, auth.DevProvider{})},
		{"bot-internal", httpapi.NewBotInternalServer(cfg, logger, nil)},
	}
	for _, listener := range listeners {
		routes, ok := listener.handler.(chi.Routes)
		if !ok {
			log.Fatalf("%s does not expose chi routes", listener.name)
		}
		if err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			rows = append(rows, fmt.Sprintf("%s\t%s\t%s", listener.name, method, route))
			return nil
		}); err != nil {
			log.Fatalf("enumerate %s routes: %v", listener.name, err)
		}
	}
	sort.Strings(rows)
	for _, row := range rows {
		fmt.Println(row)
	}
}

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
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router, ok := httpapi.NewServer(cfg, logger, nil, auth.DevProvider{}).(chi.Routes)
	if !ok {
		log.Fatal("core does not expose chi routes")
	}
	rows := []string{"html-preview\tGET\t" + httpapi.HTMLPreviewPath + "{token}"}
	if err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		rows = append(rows, fmt.Sprintf("core\t%s\t%s", method, route))
		return nil
	}); err != nil {
		log.Fatalf("enumerate core routes: %v", err)
	}
	sort.Strings(rows)
	for _, row := range rows {
		fmt.Println(row)
	}
}

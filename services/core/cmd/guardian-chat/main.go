// Command guardian-chat records a scoped, approved grant using a database operator credential.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/store"
)

func main() {
	action := flag.String("action", "", "grant or revoke")
	operator := flag.String("operator", "", "account ID of the responsible organization administrator")
	relation := flag.String("relation", "", "active teaching relation ID")
	link := flag.String("link", "", "confirmed guardian link ID")
	grantID := flag.String("grant-id", "", "exact grant ID to revoke")
	reference := flag.String("reference", "", "approved request or consent record ID, without personal data")
	flag.Parse()
	if flag.NArg() != 0 || (*action == "revoke") != (*grantID != "") || (*action != "grant" && *action != "revoke") ||
		*operator == "" || *relation == "" || *link == "" || *reference == "" || os.Getenv("DATABASE_URL") == "" {
		flag.Usage()
		os.Exit(2)
	}
	signalContext, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(signalContext, 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		slog.Error("invalid database operator connection")
		os.Exit(1)
	}
	defer pool.Close()
	id, err := store.New(pool).SetGuardianChatGrant(ctx, *operator, *relation, *link, *reference, *grantID)
	if err != nil {
		slog.Error("guardian chat operation failed", "error", err)
		os.Exit(1)
	}
	fmt.Println(id)
}

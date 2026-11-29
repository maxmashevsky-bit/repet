package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"tutor-platform/services/core/internal/backup"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "backup-tool:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("expected manifest, stage or migrate subcommand")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	switch args[0] {
	case "manifest":
		bundle := flags.String("bundle", "", "bundle directory")
		databaseBytes := flags.Int64("database-bytes", 0, "database.dump length in the input stream")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || (*bundle == "") == (*databaseBytes == 0) {
			return errors.New("usage: backup-tool manifest (--bundle DIRECTORY | --database-bytes N)")
		}
		var manifest backup.Manifest
		var err error
		if *bundle != "" {
			manifest, err = backup.CreateManifest(*bundle)
		} else {
			manifest, err = backup.StreamManifest(stdin, *databaseBytes)
		}
		if err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(manifest)
	case "stage":
		bundle := flags.String("bundle", "", "bundle directory")
		destination := flags.String("destination", "", "new staging directory")
		databaseBytes := flags.Int64("database-bytes", 0, "database.dump length in the input stream")
		manifestBytes := flags.Int64("manifest-bytes", 0, "manifest.json length in the input stream")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || *destination == "" {
			return errors.New("usage: backup-tool stage (--bundle DIRECTORY | --manifest-bytes N --database-bytes N) --destination NEW_DIRECTORY")
		}
		switch {
		case *bundle != "" && *databaseBytes == 0 && *manifestBytes == 0:
			return backup.Stage(*bundle, *destination)
		case *bundle == "" && *databaseBytes != 0 && *manifestBytes != 0:
			return backup.StageStream(stdin, *manifestBytes, *databaseBytes, *destination, stdout)
		default:
			return errors.New("stage requires either a local bundle or both stream lengths")
		}
	case "migrate":
		database := flags.String("database", "", "staging database name")
		objects := flags.String("objects", "", "staged objects directory")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || *database == "" || *objects == "" {
			return errors.New("usage: backup-tool migrate --database repet_restore_ID --objects DIRECTORY")
		}
		return backup.Migrate(ctx, *database, *objects)
	default:
		return errors.New("expected manifest, stage or migrate subcommand")
	}
}

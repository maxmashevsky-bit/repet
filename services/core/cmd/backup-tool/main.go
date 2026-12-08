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
		return errors.New("expected a backup or account erasure subcommand")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	switch args[0] {
	case "manifest":
		bundle := flags.String("bundle", "", "bundle directory")
		databaseBytes := flags.Int64("database-bytes", 0, "database.dump length in the input stream")
		sign := flags.Bool("key-stdin", false, "read a signing key line before the payload")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || (*bundle == "") == (*databaseBytes == 0) {
			return errors.New("usage: backup-tool manifest (--bundle DIRECTORY | --database-bytes N)")
		}
		var manifest backup.Manifest
		var err error
		var key []byte
		if *sign {
			key, err = backup.ReadSigningKey(stdin)
			if err != nil {
				return err
			}
		}
		if *bundle != "" {
			manifest, err = backup.CreateManifest(*bundle)
		} else {
			manifest, err = backup.StreamManifest(stdin, *databaseBytes)
		}
		if err != nil {
			return err
		}
		if *sign {
			manifest = manifest.Signed(key)
		}
		return json.NewEncoder(stdout).Encode(manifest)
	case "verify":
		databaseBytes := flags.Int64("database-bytes", 0, "database.dump length in the input stream")
		manifestBytes := flags.Int64("manifest-bytes", 0, "manifest.json length in the input stream")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || *databaseBytes <= 0 || *manifestBytes <= 0 {
			return errors.New("usage: backup-tool verify --manifest-bytes N --database-bytes N")
		}
		key, err := backup.ReadSigningKey(stdin)
		if err != nil {
			return err
		}
		return backup.VerifySignedStream(stdin, *manifestBytes, *databaseBytes, key)
	case "stage":
		bundle := flags.String("bundle", "", "bundle directory")
		destination := flags.String("destination", "", "new staging directory")
		databaseBytes := flags.Int64("database-bytes", 0, "database.dump length in the input stream")
		manifestBytes := flags.Int64("manifest-bytes", 0, "manifest.json length in the input stream")
		verify := flags.Bool("key-stdin", false, "read a verification key line before the payload")
		legacy := flags.Bool("allow-legacy-unsigned", false, "accept a separately trusted format 1 backup")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || *destination == "" {
			return errors.New("usage: backup-tool stage (--bundle DIRECTORY | --manifest-bytes N --database-bytes N) --destination NEW_DIRECTORY")
		}
		var trust = backup.ManifestTrust{AllowLegacy: *legacy}
		if *verify {
			var err error
			trust.Key, err = backup.ReadSigningKey(stdin)
			if err != nil {
				return err
			}
		}
		switch {
		case *bundle != "" && *databaseBytes == 0 && *manifestBytes == 0:
			return backup.StageVerified(*bundle, *destination, trust)
		case *bundle == "" && *databaseBytes != 0 && *manifestBytes != 0:
			return backup.StageVerifiedStream(stdin, *manifestBytes, *databaseBytes, *destination, stdout, trust)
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
	case "process-deletion":
		account := flags.String("account", "", "UUID of the account with an approved request")
		policy := flags.String("policy-version", "", "approved policy revision")
		confirmed := flags.Bool("confirm-approved-deletion", false, "confirm case approval under this policy")
		keyFromStdin := flags.Bool("key-stdin", false, "read the signing key line from stdin")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || *account == "" || *policy == "" || !*confirmed || !*keyFromStdin {
			return errors.New("usage: backup-tool process-deletion --account UUID --policy-version VERSION --confirm-approved-deletion --key-stdin")
		}
		key, err := backup.ReadSigningKey(stdin)
		if err != nil {
			return err
		}
		return backup.ProcessDeletion(ctx, *account, *policy, key, stdout)
	case "export-deletions":
		keyFromStdin := flags.Bool("key-stdin", false, "read the signing key line from stdin")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || !*keyFromStdin {
			return errors.New("usage: backup-tool export-deletions --key-stdin")
		}
		key, err := backup.ReadSigningKey(stdin)
		if err != nil {
			return err
		}
		return backup.ExportDeletionLedger(ctx, key, stdout)
	case "restore-deletions":
		database := flags.String("database", "", "staging database name")
		readLedger := flags.Bool("ledger-stdin", false, "read verification key line and signed ledger from stdin")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || *database == "" {
			return errors.New("usage: backup-tool restore-deletions --database repet_restore_ID [--ledger-stdin]")
		}
		if !*readLedger {
			return backup.RestoreDeletions(ctx, *database, nil, nil)
		}
		key, err := backup.ReadSigningKey(stdin)
		if err != nil {
			return err
		}
		return backup.RestoreDeletions(ctx, *database, stdin, key)
	default:
		return errors.New("expected a backup or account erasure subcommand")
	}
}

package backup

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/store"
)

const maxErasureLedgerBytes = 8 << 20
const erasureLedgerContext = "repet-account-erasures-v1"

type erasureLedger struct {
	Format         int                     `json:"format"`
	Entries        []domain.AccountErasure `json:"entries"`
	Authentication string                  `json:"hmac_sha256"`
}

func ProcessDeletion(ctx context.Context, account, policy string, key []byte, output io.Writer) error {
	if len(key) != 32 {
		return errors.New("deletion ledger requires a signing key")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	current, err := currentPrivacyPool(ctx)
	if err != nil {
		return err
	}
	defer current.Close()
	if _, err := store.New(current).ProcessApprovedAccountDeletion(ctx, account, policy); err != nil {
		return errors.New("cannot process confirmed deletion; verify the pending request and approved policy revision")
	}
	if err := writeDeletionLedger(ctx, current, key, output); err != nil {
		return errors.New("confirmed deletion committed, but the ledger could not be published; retry export")
	}
	return nil
}

func ExportDeletionLedger(ctx context.Context, key []byte, output io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	current, err := currentPrivacyPool(ctx)
	if err != nil {
		return err
	}
	defer current.Close()
	return writeDeletionLedger(ctx, current, key, output)
}

func writeDeletionLedger(ctx context.Context, current *pgxpool.Pool, key []byte, output io.Writer) error {
	entries, err := currentErasures(ctx, current)
	if err != nil {
		return err
	}
	data, err := encodeDeletionLedger(entries, key)
	if err != nil {
		return err
	}
	_, err = output.Write(data)
	return err
}

// RestoreDeletions merges the signed independent ledger with erasures in the
// current database, then applies both to the staged database before activation.
func RestoreDeletions(ctx context.Context, database string, external io.Reader, key []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	stageConfig, err := migrationConfig(database, os.Getenv)
	if err != nil {
		return err
	}
	var entries []domain.AccountErasure
	if external != nil {
		entries, err = decodeDeletionLedger(external, key)
		if err != nil {
			return err
		}
	}
	current, err := currentPrivacyPool(ctx)
	if err != nil {
		return err
	}
	defer current.Close()
	live, err := currentErasures(ctx, current)
	if err != nil {
		return err
	}
	stage, err := pgxpool.NewWithConfig(ctx, stageConfig)
	if err != nil {
		return errors.New("cannot initialize staging database for deletion replay")
	}
	defer stage.Close()
	if err := store.New(stage).ReplayAccountErasures(ctx, append(entries, live...)); err != nil {
		return errors.New("could not replay confirmed deletions in the staged database")
	}
	return nil
}

func currentPrivacyPool(ctx context.Context) (*pgxpool.Pool, error) {
	cfg, err := databaseConfig("repet", os.Getenv, true)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("cannot initialize the current database for account erasures")
	}
	return pool, nil
}

func currentErasures(ctx context.Context, current *pgxpool.Pool) ([]domain.AccountErasure, error) {
	var migrated bool
	err := current.QueryRow(ctx, `select exists(select 1 from public.schema_migrations where version='0052_account_erasure')`).Scan(&migrated)
	if err != nil {
		return nil, errors.New("cannot determine account erasure migration state")
	}
	if !migrated {
		return []domain.AccountErasure{}, nil
	}
	entries, err := store.New(current).AccountErasures(ctx)
	if err != nil {
		return nil, errors.New("cannot read confirmed account erasures")
	}
	return entries, nil
}

func encodeDeletionLedger(entries []domain.AccountErasure, key []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, errors.New("deletion ledger requires a signing key")
	}
	payload, err := json.Marshal(entries)
	if err != nil {
		return nil, errors.New("cannot encode account erasures")
	}
	data, err := json.Marshal(erasureLedger{1, entries, authenticatePayload(key, erasureLedgerContext, payload)})
	if err != nil || len(data)+1 > maxErasureLedgerBytes {
		return nil, errors.New("cannot encode deletion ledger within size limit")
	}
	return append(data, '\n'), nil
}

func decodeDeletionLedger(input io.Reader, key []byte) ([]domain.AccountErasure, error) {
	data, err := io.ReadAll(io.LimitReader(input, maxErasureLedgerBytes+1))
	if err != nil || len(data) > maxErasureLedgerBytes {
		return nil, errors.New("cannot read deletion ledger within size limit")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var ledger erasureLedger
	if err := dec.Decode(&ledger); err != nil || ledger.Format != 1 || ledger.Entries == nil || !validHash(ledger.Authentication) {
		return nil, errors.New("invalid deletion ledger")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("unexpected trailing deletion ledger data")
	}
	payload, err := json.Marshal(ledger.Entries)
	if err != nil || len(key) != 32 || !hmac.Equal([]byte(ledger.Authentication), []byte(authenticatePayload(key, erasureLedgerContext, payload))) {
		return nil, errors.New("deletion ledger authentication failed")
	}
	return ledger.Entries, nil
}

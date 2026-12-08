package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
)

func TestCatalogWriteGuardFingerprint(t *testing.T) {
	input := domain.ExerciseInput{Kind: "text", Prompt: "Question", Difficulty: 1, Config: json.RawMessage(`{"z":9007199254740993,"a":1}`), AnswerKey: domain.AnswerKeyInput{Answer: "private answer"}}
	fingerprint, err := catalogExerciseFingerprint(input, 7)
	if err != nil || len(fingerprint) != 64 {
		t.Fatalf("fingerprint: %q %v", fingerprint, err)
	}
	reordered := input
	reordered.Config = json.RawMessage(`{ "a": 1, "z": 9007199254740993 }`)
	got, err := catalogExerciseFingerprint(reordered, 7)
	if err != nil || got != fingerprint {
		t.Fatalf("JSON object order changed fingerprint: %q %v", got, err)
	}
	for name, change := range map[string]func(*domain.ExerciseInput){
		"prompt":                   func(in *domain.ExerciseInput) { in.Prompt += " changed" },
		"private key":              func(in *domain.ExerciseInput) { in.AnswerKey.Answer += " changed" },
		"config integer precision": func(in *domain.ExerciseInput) { in.Config = json.RawMessage(`{"a":1,"z":9007199254740992}`) },
		"media":                    func(in *domain.ExerciseInput) { in.Media = []domain.ExerciseMedia{{AssetID: "asset", Alt: "figure"}} },
	} {
		t.Run(name, func(t *testing.T) {
			changed := input
			change(&changed)
			got, err := catalogExerciseFingerprint(changed, 7)
			if err != nil || got == fingerprint {
				t.Fatalf("changed payload reused fingerprint: %q %v", got, err)
			}
		})
	}
	got, err = catalogExerciseFingerprint(input, 8)
	if err != nil || got == fingerprint {
		t.Fatal("expected revision must be fingerprinted")
	}
}

func TestCatalogWriteGuardValidation(t *testing.T) {
	for _, nonce := range []string{"request-123", "A_B.C:123", strings.Repeat("a", 128)} {
		if !ValidCatalogRequestNonce(nonce) {
			t.Errorf("valid nonce rejected: %q", nonce)
		}
	}
	for _, nonce := range []string{"", "short", " leading-space", "line\nbreak", "кириллица", strings.Repeat("a", 129)} {
		if ValidCatalogRequestNonce(nonce) {
			t.Errorf("invalid nonce accepted: %q", nonce)
		}
	}
	for _, revision := range [][]int{{0}, {-1}, {maxCatalogVersion}, {1, 2}} {
		if !errors.Is(validateCatalogRevision(revision), apperr.ErrBadRequest) {
			t.Errorf("invalid revision accepted: %v", revision)
		}
	}
	for _, revision := range [][]int{nil, {1}, {maxCatalogVersion - 1}} {
		if err := validateCatalogRevision(revision); err != nil {
			t.Errorf("trusted/valid revision rejected: %v: %v", revision, err)
		}
	}
}

type catalogGuardRow struct {
	revision int
	err      error
}

func (r catalogGuardRow) Scan(dest ...any) error {
	if r.err == nil {
		*dest[0].(*int) = r.revision
	}
	return r.err
}

type catalogGuardTx struct {
	pgx.Tx
	row  catalogGuardRow
	sql  string
	args []any
}

func (tx *catalogGuardTx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	tx.sql, tx.args = sql, args
	return tx.row
}

func TestCatalogWriteGuardCAS(t *testing.T) {
	tx := &catalogGuardTx{row: catalogGuardRow{revision: 8}}
	got, err := advanceLearningDraft(t.Context(), tx, "lesson", 7)
	if err != nil || got != 8 || len(tx.args) != 2 || tx.args[1] != 7 || !strings.Contains(tx.sql, "draft_revision=$2") {
		t.Fatalf("CAS predicate missing: %d %v %s %v", got, err, tx.sql, tx.args)
	}
	tx.row.err = pgx.ErrNoRows
	if _, err := advanceLearningDraft(t.Context(), tx, "lesson", 7); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("stale CAS must conflict: %v", err)
	}
	tx.row = catalogGuardRow{revision: 9}
	if _, err := advanceLearningDraft(t.Context(), tx, "lesson"); err != nil || tx.args[1] != nil {
		t.Fatalf("trusted caller compatibility: %v %v", err, tx.args)
	}
}

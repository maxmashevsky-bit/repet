package backup

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"tutor-platform/services/core/internal/domain"
)

func TestSignedBackupProvenance(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	wrong := bytes.Repeat([]byte{2}, 32)
	legacy := Manifest{Format: 1, DatabaseSHA256: strings.Repeat("a", 64), ObjectsSHA256: strings.Repeat("b", 64)}
	signed := legacy.Signed(key)
	trust := ManifestTrust{Key: key}
	if err := trust.verify(signed); err != nil {
		t.Fatal(err)
	}
	if err := (ManifestTrust{Key: wrong, AllowLegacy: true}).verify(signed); err == nil {
		t.Fatal("wrong backup signing key was accepted")
	}
	changed := signed
	changed.DatabaseSHA256 = strings.Repeat("c", 64)
	if err := trust.verify(changed); err == nil {
		t.Fatal("rehashed foreign backup was accepted")
	}
	if err := trust.verify(legacy); err == nil {
		t.Fatal("unsigned backup was accepted without an explicit opt-in")
	}
	if err := (ManifestTrust{AllowLegacy: true}).verify(legacy); err != nil {
		t.Fatal(err)
	}
}

func TestSignedDeletionLedgerRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	entry := domain.AccountErasure{
		UserID: "00000000-0000-4000-8000-000000000002", OrganizationID: "00000000-0000-4000-8000-000000000001",
		AppliedAt: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), PolicyVersion: "synthetic-v1",
	}
	signed, err := encodeDeletionLedger([]domain.AccountErasure{entry}, key)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := decodeDeletionLedger(bytes.NewReader(signed), key)
	if err != nil || len(entries) != 1 || entries[0] != entry {
		t.Fatalf("roundtrip signed ledger %v %v", entries, err)
	}
	for _, ledger := range [][]byte{
		bytes.ReplaceAll(signed, []byte("synthetic-v1"), []byte("changed-policy")),
		append(signed, []byte("{\"unexpected\":true}")...),
		signed[:len(signed)-5],
	} {
		if _, err := decodeDeletionLedger(bytes.NewReader(ledger), key); err == nil {
			t.Fatal("changed ledger was accepted")
		}
	}
	if _, err := decodeDeletionLedger(bytes.NewReader(signed), bytes.Repeat([]byte{2}, 32)); err == nil {
		t.Fatal("ledger with wrong key was accepted")
	}
}

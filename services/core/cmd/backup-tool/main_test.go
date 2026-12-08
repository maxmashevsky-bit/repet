package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestManifestCLIContract(t *testing.T) {
	bundle := t.TempDir()
	dump := []byte("PGDMPsynthetic")
	archive := []byte("hash only; manifest does not extract")
	for name, value := range map[string][]byte{"database.dump": dump, "objects.tar.gz": archive, "ignored": []byte("not a payload")} {
		if err := os.WriteFile(filepath.Join(bundle, name), value, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var stdout bytes.Buffer
	if err := run(context.Background(), []string{"manifest", "--bundle", bundle}, nil, &stdout); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	dbHash, objectHash := sha256.Sum256(dump), sha256.Sum256(archive)
	if len(got) != 3 || got["format"] != float64(1) || got["database_sha256"] != hex.EncodeToString(dbHash[:]) || got["objects_sha256"] != hex.EncodeToString(objectHash[:]) {
		t.Fatalf("unexpected stdout: %s", &stdout)
	}
	if _, err := os.Stat(filepath.Join(bundle, "manifest.json")); !os.IsNotExist(err) {
		t.Fatal("manifest command must not write manifest.json")
	}
}

func TestCLIRejectsInvalidArgumentsWithoutDatabaseCalls(t *testing.T) {
	for _, args := range [][]string{
		nil, {"unknown"}, {"manifest"}, {"manifest", "--bundle", "/unused", "extra"},
		{"manifest", "--filename", "other"}, {"stage", "--bundle", "/unused"},
		{"stage", "--destination", "/unused"}, {"migrate"},
		{"migrate", "--database", "production", "--objects", "/unused"},
		{"migrate", "--database", "repet_restore_test", "--objects", "/unused", "extra"},
		{"process-deletion", "--account", "00000000-0000-4000-8000-000000000099", "--policy-version", "test", "--confirm-approved-deletion"},
	} {
		var stdout bytes.Buffer
		if err := run(context.Background(), args, nil, &stdout); err == nil {
			t.Errorf("accepted arguments %q", args)
		}
		if stdout.Len() != 0 {
			t.Fatalf("unexpected stdout for failure: %q", stdout.String())
		}
	}
}

func TestMigrateCLIRequiresStagedObjectsBeforeDatabaseAccess(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DATABASE_URL_FILE", "")
	for _, objects := range [][]string{nil, {"--objects", ""}} {
		args := append([]string{"migrate", "--database", "repet_restore_test"}, objects...)
		err := run(t.Context(), args, nil, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "usage: backup-tool migrate --database repet_restore_ID --objects DIRECTORY") {
			t.Fatalf("expected usage for missing objects path, got %v", err)
		}
	}
	err := run(t.Context(), []string{"migrate", "--database", "repet_restore_test", "--objects", "/unused"}, nil, &bytes.Buffer{})
	if err == nil || err.Error() != "DATABASE_URL or DATABASE_URL_FILE is required" {
		t.Fatalf("expected database configuration check with both flags, got %v", err)
	}
}

func TestStageCLIRoundtripWithoutDatabaseCalls(t *testing.T) {
	bundle := t.TempDir()
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "./", Mode: 0755, Typeflag: tar.TypeDir}); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: "./objects/value", Mode: 0644, Size: 5, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"database.dump": []byte("PGDMPtest"), "objects.tar.gz": archive.Bytes()} {
		if err := os.WriteFile(filepath.Join(bundle, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var stdout bytes.Buffer
	if err := run(context.Background(), []string{"manifest", "--bundle", bundle}, nil, &stdout); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "manifest.json"), stdout.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	destination := filepath.Join(t.TempDir(), ".restore-cli")
	stageArgs := []string{"stage", "--bundle", bundle, "--destination", destination}
	if err := run(context.Background(), stageArgs, nil, &stdout); err == nil || !strings.Contains(err.Error(), "unsigned format 1") {
		t.Fatalf("unsigned bundle was not rejected by default: %v", err)
	}
	if err := run(context.Background(), append(stageArgs, "--allow-legacy-unsigned"), nil, &stdout); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() != 0 {
		t.Fatal("stage must be silent on success")
	}
	got, err := os.ReadFile(filepath.Join(destination, "objects/value"))
	if err != nil || string(got) != "hello" {
		t.Fatalf("roundtrip content: %q, %v", got, err)
	}

	dump := []byte("PGDMPtest")
	dbBytes := strconv.Itoa(len(dump))
	var streamedManifest bytes.Buffer
	stream := func(parts ...[]byte) *bytes.Reader { return bytes.NewReader(bytes.Join(parts, nil)) }
	if err := run(context.Background(), []string{"manifest", "--database-bytes", dbBytes},
		stream(dump, archive.Bytes()), &streamedManifest); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(bundle, "manifest.json"))
	if err != nil || !bytes.Equal(manifest, streamedManifest.Bytes()) {
		t.Fatalf("streamed manifest differs from bundle manifest: %v", err)
	}
	if err := run(context.Background(), []string{"manifest", "--database-bytes", dbBytes},
		stream(dump, archive.Bytes()[:archive.Len()-1]), &bytes.Buffer{}); err == nil {
		t.Fatal("manifest accepted truncated gzip stream")
	}
	for _, tc := range []struct {
		name      string
		dump      []byte
		archive   []byte
		size      string
		shouldErr bool
	}{
		{"valid", dump, archive.Bytes(), strconv.Itoa(len(manifest)), false},
		{"replaced-dump", []byte("PGDMPfake"), archive.Bytes(), strconv.Itoa(len(manifest)), true},
		{"short-dump", dump[:len(dump)-1], nil, strconv.Itoa(len(manifest)), true},
		{"trailing-data", dump, bytes.Join([][]byte{archive.Bytes(), []byte("x")}, nil), strconv.Itoa(len(manifest)), true},
		{"oversize-manifest", dump, archive.Bytes(), "4097", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "stage")
			var verifiedDump bytes.Buffer
			err := run(context.Background(), []string{"stage", "--allow-legacy-unsigned", "--manifest-bytes", tc.size, "--database-bytes", dbBytes, "--destination", dest},
				stream(manifest, tc.dump, tc.archive), &verifiedDump)
			if tc.shouldErr {
				if err == nil {
					t.Fatal("invalid stream accepted")
				}
				if _, err := os.Stat(dest); !os.IsNotExist(err) {
					t.Fatalf("failed stream left a stage directory: %v", err)
				}
				return
			}
			if err != nil || !bytes.Equal(verifiedDump.Bytes(), dump) {
				t.Fatalf("stage did not emit the exact verified database bytes: %v", err)
			}
			if staged, err := os.ReadFile(filepath.Join(dest, "objects/value")); err != nil || string(staged) != "hello" {
				t.Fatalf("staged content: %q, %v", staged, err)
			}
		})
	}
}

func TestVerifyCLIChecksSignedBundle(t *testing.T) {
	makeArchive := func(value string) []byte {
		var archive bytes.Buffer
		gz := gzip.NewWriter(&archive)
		tw := tar.NewWriter(gz)
		if err := tw.WriteHeader(&tar.Header{Name: "objects/value", Mode: 0600, Size: int64(len(value))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(value)); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		return archive.Bytes()
	}
	archive := makeArchive("valid object")
	dump := []byte("PGDMPvalid")
	key := []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)) + "\n")
	otherKey := []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)) + "\n")
	dbBytes := strconv.Itoa(len(dump))
	stream := func(parts ...[]byte) *bytes.Reader { return bytes.NewReader(bytes.Join(parts, nil)) }
	var signed, unsigned bytes.Buffer
	if err := run(t.Context(), []string{"manifest", "--database-bytes", dbBytes, "--key-stdin"}, stream(key, dump, archive), &signed); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), []string{"manifest", "--database-bytes", dbBytes}, stream(dump, archive), &unsigned); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                   string
		key, manifest, payload []byte
		wantError              string
	}{
		{"signed", key, signed.Bytes(), bytes.Join([][]byte{dump, archive}, nil), ""},
		{"wrong key", otherKey, signed.Bytes(), nil, "authentication failed"},
		{"unsigned", key, unsigned.Bytes(), nil, "unsigned format 1"},
		{"changed dump", key, signed.Bytes(), []byte("PGDMPwrong"), "database.dump SHA256"},
		{"changed archive", key, signed.Bytes(), bytes.Join([][]byte{dump, makeArchive("changed object")}, nil), "objects.tar.gz SHA256"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			args := []string{"verify", "--manifest-bytes", strconv.Itoa(len(tc.manifest)), "--database-bytes", dbBytes}
			err := run(t.Context(), args, stream(tc.key, tc.manifest, tc.payload), &output)
			if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("verify returned %v, expected %q", err, tc.wantError)
			}
			if output.Len() != 0 {
				t.Fatal("verify must not emit backup data")
			}
		})
	}
}

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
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
	if err := run(context.Background(), []string{"stage", "--bundle", bundle, "--destination", destination}, nil, &stdout); err != nil {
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
			err := run(context.Background(), []string{"stage", "--manifest-bytes", tc.size, "--database-bytes", dbBytes, "--destination", dest},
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

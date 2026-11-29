package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testEntry struct {
	name, data string
	kind       byte
	link       string
}

func tarBytes(t *testing.T, entries ...testEntry) []byte {
	t.Helper()
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	for _, entry := range entries {
		kind := entry.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		h := &tar.Header{Name: entry.name, Mode: 07777, Typeflag: kind, Linkname: entry.link, Size: int64(len(entry.data))}
		if kind == tar.TypeXGlobalHeader {
			h = &tar.Header{Typeflag: kind, PAXRecords: map[string]string{"comment": "not an object"}}
		}
		if kind == tar.TypeChar || kind == tar.TypeBlock {
			h.Devmajor, h.Devminor = 1, 3
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if entry.data != "" {
			if _, err := io.WriteString(w, entry.data); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func zipBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func writeTestFile(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func bundleFor(t *testing.T, archive []byte) string {
	t.Helper()
	bundle := t.TempDir()
	writeTestFile(t, filepath.Join(bundle, "database.dump"), []byte("PGDMP\x01test-dump"))
	writeTestFile(t, filepath.Join(bundle, "objects.tar.gz"), archive)
	refreshManifest(t, bundle)
	return bundle
}

func refreshManifest(t *testing.T, bundle string) {
	t.Helper()
	m, err := CreateManifest(bundle)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(bundle, "manifest.json"), data)
}

func assertAbsent(t *testing.T, name string) {
	t.Helper()
	if _, err := os.Lstat(name); !os.IsNotExist(err) {
		t.Fatalf("expected absent %s, got %v", name, err)
	}
}

func assertContent(t *testing.T, name, want string) {
	t.Helper()
	got, err := os.ReadFile(name)
	if err != nil || string(got) != want {
		t.Fatalf("%s: got %q, %v; want %q", name, got, err, want)
	}
}

func TestStageAcceptedLayoutsAndModes(t *testing.T) {
	for _, prefix := range []string{"", "./"} {
		t.Run("prefix="+prefix, func(t *testing.T) {
			entries := []testEntry{{prefix + "objects/", "", tar.TypeDir, ""}, {prefix + "objects/sub/value", "contents", tar.TypeReg, ""}, {prefix + "objects/empty", "", tar.TypeReg, ""}}
			if prefix != "" {
				entries = append([]testEntry{{"./", "", tar.TypeDir, ""}}, entries...)
			}
			bundle := bundleFor(t, zipBytes(t, tarBytes(t, entries...)))
			destination := filepath.Join(t.TempDir(), ".restore-test")
			if err := Stage(bundle, destination); err != nil {
				t.Fatal(err)
			}
			assertContent(t, filepath.Join(destination, "objects/sub/value"), "contents")
			assertContent(t, filepath.Join(destination, "objects/empty"), "")
			err := filepath.WalkDir(destination, func(name string, _ os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				info, err := os.Lstat(name)
				if err != nil {
					return err
				}
				want := os.FileMode(0600)
				if info.IsDir() {
					want = 0700
				}
				if info.Mode().Perm() != want || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
					t.Errorf("%s mode %v, want %v", name, info.Mode(), want)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStageRejectsPathsAndTypesPreservingSentinels(t *testing.T) {
	cases := []testEntry{
		{"/objects/absolute", "", tar.TypeReg, ""},
		{"../escape", "", tar.TypeReg, ""},
		{"objects/../escape", "", tar.TypeReg, ""},
		{"./objects/a/../../escape", "", tar.TypeReg, ""},
		{"objects/..", "", tar.TypeDir, ""},
		{"objects/\\escape", "", tar.TypeReg, ""},
		{"objects\\escape", "", tar.TypeReg, ""},
		{"objects//ambiguous", "", tar.TypeReg, ""},
		{"objects/./ambiguous", "", tar.TypeReg, ""},
		{"notobjects/file", "", tar.TypeReg, ""},
		{"objects", "", tar.TypeReg, ""},
		{"objects/link", "", tar.TypeSymlink, "../../currentobjects/sentinel"},
		{"objects/link", "", tar.TypeLink, "objects/ok"},
		{"objects/dev", "", tar.TypeChar, ""},
		{"objects/dev", "", tar.TypeBlock, ""},
		{"objects/fifo", "", tar.TypeFifo, ""},
		{"objects/metadata", "", tar.TypeXGlobalHeader, ""},
	}
	for _, entry := range cases {
		t.Run(entry.name+string(entry.kind), func(t *testing.T) {
			parent := t.TempDir()
			current := filepath.Join(parent, "currentobjects")
			if err := os.Mkdir(current, 0700); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(current, "sentinel"), []byte("untouched"))
			bundle := bundleFor(t, zipBytes(t, tarBytes(t, testEntry{"objects/ok", "created before failure", tar.TypeReg, ""}, entry)))
			destination := filepath.Join(parent, ".restore-test")
			if err := Stage(bundle, destination); err == nil {
				t.Fatal("unsafe archive accepted")
			}
			assertAbsent(t, destination)
			assertContent(t, filepath.Join(current, "sentinel"), "untouched")
			assertAbsent(t, filepath.Join(parent, "escape"))
		})
	}
}

func TestStageRejectsDuplicatesAndConflicts(t *testing.T) {
	for _, entries := range [][]testEntry{
		{{"objects/file", "one", tar.TypeReg, ""}, {"./objects/file", "two", tar.TypeReg, ""}},
		{{"objects/file", "one", tar.TypeReg, ""}, {"objects/file/child", "two", tar.TypeReg, ""}},
		{{"objects/file/", "", tar.TypeDir, ""}, {"objects/file", "two", tar.TypeReg, ""}},
	} {
		bundle := bundleFor(t, zipBytes(t, tarBytes(t, entries...)))
		destination := filepath.Join(t.TempDir(), "stage")
		if err := Stage(bundle, destination); err == nil {
			t.Fatal("duplicate/conflict accepted")
		}
		assertAbsent(t, destination)
	}
}

func TestStageRejectsCorruptionAndTrailingData(t *testing.T) {
	raw := tarBytes(t, testEntry{"objects/file", "hello", tar.TypeReg, ""})
	valid := zipBytes(t, raw)
	crc := bytes.Clone(valid)
	crc[len(crc)-8] ^= 0xff
	badHeader := bytes.Clone(raw)
	badHeader[0] ^= 1
	cases := map[string][]byte{
		"not gzip":              []byte("not gzip"),
		"gzip truncated":        valid[:len(valid)-4],
		"gzip CRC":              crc,
		"tar header checksum":   zipBytes(t, badHeader),
		"tar header truncated":  zipBytes(t, raw[:100]),
		"tar payload truncated": zipBytes(t, raw[:515]),
		"no end records":        zipBytes(t, raw[:len(raw)-1024]),
		"one end record":        zipBytes(t, raw[:len(raw)-512]),
		"nonzero tar tail":      zipBytes(t, append(bytes.Clone(raw), 1)),
		"large zero tail":       zipBytes(t, append(bytes.Clone(raw), make([]byte, maxPadding+1)...)),
		"gzip concatenation":    append(bytes.Clone(valid), zipBytes(t, nil)...),
		"compressed garbage":    append(bytes.Clone(valid), 0),
		"empty tar":             zipBytes(t, tarBytes(t)),
	}
	for name, archive := range cases {
		t.Run(name, func(t *testing.T) {
			bundle := bundleFor(t, archive)
			destination := filepath.Join(t.TempDir(), "stage")
			if err := Stage(bundle, destination); err == nil {
				t.Fatal("corrupt archive accepted")
			}
			assertAbsent(t, destination)
		})
	}
}

func TestArchiveLimits(t *testing.T) {
	entries := []testEntry{{"objects/a", "1234", tar.TypeReg, ""}, {"objects/b", "5678", tar.TypeReg, ""}}
	archive := zipBytes(t, tarBytes(t, entries...))
	for name, limit := range map[string]limits{
		"per file": {100, 3, 1024, 10},
		"total":    {7, 4, 1024, 10},
		"count":    {100, 4, 1024, 1},
		"boundary": {8, 4, 1024, 2},
	} {
		t.Run(name, func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			err = extract(bytes.NewReader(archive), root, limit)
			if (err == nil) != (name == "boundary") {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
	if MaxTotalBytes != 20<<30 || MaxFileBytes != 64<<20 || MaxFiles != 100000 {
		t.Fatal("production limit changed")
	}
}

func TestArchiveDirectoryLimitsAndAllowedPadding(t *testing.T) {
	for name, tc := range map[string]struct {
		entries []testEntry
		padding int
		ok      bool
	}{
		"file boundary with explicit directory": {
			[]testEntry{{"objects/", "", tar.TypeDir, ""}, {"objects/a", "a", tar.TypeReg, ""}, {"objects/b", "b", tar.TypeReg, ""}}, 1024, true,
		},
		"implicit directory limit": {
			[]testEntry{{"objects/a/b/file", "x", tar.TypeReg, ""}}, 0, false,
		},
		"repeated directory entry limit": {
			[]testEntry{{"objects/", "", tar.TypeDir, ""}, {"objects/", "", tar.TypeDir, ""}, {"objects/", "", tar.TypeDir, ""}, {"objects/", "", tar.TypeDir, ""}, {"objects/", "", tar.TypeDir, ""}, {"objects/", "", tar.TypeDir, ""}}, 0, false,
		},
		"small zero padding": {
			[]testEntry{{"objects/", "", tar.TypeDir, ""}}, 512, true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			raw := append(tarBytes(t, tc.entries...), make([]byte, tc.padding)...)
			err = extract(bytes.NewReader(zipBytes(t, raw)), root, limits{100, 64, 1024, 2})
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}

func TestObjectPathRejectsInvalidNames(t *testing.T) {
	for _, name := range []string{"", "/objects/a", "objects/../a", "objects/a\\b", "objects/\x00a", "././objects/a", "C:/objects/a", "objects/" + strings.Repeat("x", maxPathBytes)} {
		if _, err := objectPath(name, false); err == nil {
			t.Errorf("accepted invalid path %q", name)
		}
	}
}

func TestArchiveRejectsPAXAndOversizedHeaders(t *testing.T) {
	var pax bytes.Buffer
	w := tar.NewWriter(&pax)
	if err := w.WriteHeader(&tar.Header{Name: "objects/file", Mode: 0600, Typeflag: tar.TypeReg, PAXRecords: map[string]string{"comment": "extension"}, Format: tar.FormatPAX}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	var oversized bytes.Buffer
	w = tar.NewWriter(&oversized)
	if err := w.WriteHeader(&tar.Header{Name: "objects/oversized", Mode: 0600, Typeflag: tar.TypeReg, Size: MaxFileBytes + 1}); err != nil {
		t.Fatal(err)
	}
	// No large payload is allocated: the declared size must fail before copying.
	for name, data := range map[string][]byte{"PAX extension": pax.Bytes(), "oversized header": oversized.Bytes()} {
		t.Run(name, func(t *testing.T) {
			bundle := bundleFor(t, zipBytes(t, data))
			destination := filepath.Join(t.TempDir(), "stage")
			if err := Stage(bundle, destination); err == nil {
				t.Fatal("unsupported archive accepted")
			}
			assertAbsent(t, destination)
		})
	}
}

func TestStageExistingDestinationNeverTouched(t *testing.T) {
	bundle := bundleFor(t, zipBytes(t, tarBytes(t, testEntry{"objects/new", "new", tar.TypeReg, ""})))
	for _, kind := range []string{"directory", "file", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			parent := t.TempDir()
			destination := filepath.Join(parent, "existing")
			target := filepath.Join(parent, "sentinel")
			writeTestFile(t, target, []byte("keep"))
			switch kind {
			case "directory":
				if err := os.Mkdir(destination, 0700); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(destination, "sentinel"), []byte("keep"))
			case "file":
				writeTestFile(t, destination, []byte("keep"))
			case "symlink":
				if err := os.Symlink(target, destination); err != nil {
					t.Fatal(err)
				}
			}
			if err := Stage(bundle, destination); err == nil {
				t.Fatal("existing destination accepted")
			}
			if _, err := os.Lstat(destination); err != nil {
				t.Fatal("existing destination removed:", err)
			}
			assertContent(t, target, "keep")
			if kind == "directory" {
				assertContent(t, filepath.Join(destination, "sentinel"), "keep")
			} else {
				assertContent(t, destination, "keep")
			}
		})
	}
	destination := filepath.Join(t.TempDir(), "missing-parent", "stage")
	if err := Stage(bundle, destination); err == nil {
		t.Fatal("missing parent accepted")
	}
	assertAbsent(t, filepath.Dir(destination))
}

func TestStageRejectsSharedWritableParent(t *testing.T) {
	bundle := bundleFor(t, zipBytes(t, tarBytes(t, testEntry{"objects/", "", tar.TypeDir, ""})))
	parent := t.TempDir()
	if err := os.Chmod(parent, 0777); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(parent, "sentinel"), []byte("keep"))
	destination := filepath.Join(parent, "stage")
	if err := Stage(bundle, destination); err == nil {
		t.Fatal("shared writable staging parent accepted")
	}
	assertAbsent(t, destination)
	assertContent(t, filepath.Join(parent, "sentinel"), "keep")
}

func TestStageRequiresHashesSignatureAndManifest(t *testing.T) {
	for _, mutation := range []string{"database hash", "objects hash", "signature", "manifest missing", "manifest invalid", "manifest symlink", "database symlink", "objects symlink"} {
		t.Run(mutation, func(t *testing.T) {
			bundle := bundleFor(t, zipBytes(t, tarBytes(t, testEntry{"objects/", "", tar.TypeDir, ""})))
			switch mutation {
			case "database hash":
				writeTestFile(t, filepath.Join(bundle, "database.dump"), []byte("PGDMPdifferent"))
			case "objects hash":
				writeTestFile(t, filepath.Join(bundle, "objects.tar.gz"), []byte("different"))
			case "signature":
				writeTestFile(t, filepath.Join(bundle, "database.dump"), []byte("NOTPGDMP"))
				data, _ := os.ReadFile(filepath.Join(bundle, "manifest.json"))
				var m Manifest
				if err := json.Unmarshal(data, &m); err != nil {
					t.Fatal(err)
				}
				h := sha256.Sum256([]byte("NOTPGDMP"))
				m.DatabaseSHA256 = hex.EncodeToString(h[:])
				data, _ = json.Marshal(m)
				writeTestFile(t, filepath.Join(bundle, "manifest.json"), data)
			case "manifest missing":
				if err := os.Remove(filepath.Join(bundle, "manifest.json")); err != nil {
					t.Fatal(err)
				}
			case "manifest invalid":
				writeTestFile(t, filepath.Join(bundle, "manifest.json"), []byte(`{}`))
			default:
				name := strings.TrimSuffix(mutation, " symlink")
				name = map[string]string{"database": "database.dump", "objects": "objects.tar.gz", "manifest": "manifest.json"}[name]
				old := filepath.Join(bundle, name)
				if err := os.Rename(old, old+".target"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(name+".target", old); err != nil {
					t.Fatal(err)
				}
			}
			destination := filepath.Join(t.TempDir(), "stage")
			if err := Stage(bundle, destination); err == nil {
				t.Fatal("invalid bundle accepted")
			}
			assertAbsent(t, destination)
		})
	}
}

func TestReadManifestStrict(t *testing.T) {
	hash := strings.Repeat("a", 64)
	valid := `{"format":1,"database_sha256":"` + hash + `","objects_sha256":"` + hash + `"}`
	if _, err := readManifest(strings.NewReader(valid)); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{
		`{}`, `[]`, `null`, valid + `{}`, valid + `x`, valid[:len(valid)-1],
		strings.Replace(valid, `"format":1`, `"format":1,"format":1`, 1),
		strings.Replace(valid, `"format":1`, `"format":2`, 1),
		strings.Replace(valid, `"format":1`, `"format":1.0`, 1),
		strings.Replace(valid, `"format":1`, `"format":"1"`, 1),
		strings.Replace(valid, `"format":1`, `"format":1,"filename":"../bad"`, 1),
		strings.Replace(valid, hash, strings.Repeat("A", 64), 1),
		strings.Replace(valid, hash, strings.Repeat("a", 63), 1),
		strings.Replace(valid, hash, strings.Repeat("g", 64), 1),
		strings.Replace(valid, `"`+hash+`"`, `null`, 1),
		valid + strings.Repeat(" ", maxManifestBytes),
	} {
		if _, err := readManifest(strings.NewReader(data)); err == nil {
			t.Errorf("accepted invalid manifest %q", data[:min(len(data), 200)])
		}
	}
}

func TestCleanupDoesNotRemoveReplacedDirectory(t *testing.T) {
	parentDir := t.TempDir()
	parent, err := os.OpenRoot(parentDir)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	if err := parent.Mkdir("stage", 0700); err != nil {
		t.Fatal(err)
	}
	stage, err := parent.OpenRoot("stage")
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	identity, err := stage.Stat(".")
	if err != nil {
		t.Fatal(err)
	}
	if err := stage.WriteFile("own", []byte("own"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := parent.Rename("stage", "moved"); err != nil {
		t.Fatal(err)
	}
	if err := parent.Mkdir("stage", 0700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(parentDir, "stage/sentinel"), []byte("keep"))
	if err := removeOwnedStage(parent, stage, "stage", identity); err == nil {
		t.Fatal("directory replacement not reported")
	}
	assertContent(t, filepath.Join(parentDir, "stage/sentinel"), "keep")
	assertAbsent(t, filepath.Join(parentDir, "moved/own"))
}

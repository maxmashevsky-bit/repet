package backup

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

type objectRef struct {
	key, kind, hash string
	size            int64
	required        bool
}

type objectRows struct {
	pgx.Rows
	refs []objectRef
	err  error
}

func (r *objectRows) Next() bool { return len(r.refs) != 0 }
func (r *objectRows) Err() error { return r.err }
func (r *objectRows) Scan(dest ...any) error {
	ref := r.refs[0]
	r.refs = r.refs[1:]
	*dest[0].(*string) = ref.key
	*dest[1].(*string) = ref.kind
	*dest[2].(*int64) = ref.size
	*dest[3].(*string) = ref.hash
	*dest[4].(*bool) = ref.required
	return nil
}

func privateObjectsDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "objects")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestVerifyStagedObjects(t *testing.T) {
	chat := objectRef{strings.Repeat("a", 64), "chat file", "", 4, true}
	pdf := objectRef{strings.Repeat("b", 64), "PDF source", fmt.Sprintf("%x", sha256.Sum256([]byte("original"))), 8, true}
	asset := objectRef{strings.Repeat("c", 64), "PDF asset", fmt.Sprintf("%x", sha256.Sum256([]byte("image"))), 5, true}
	expired := objectRef{strings.Repeat("d", 64), "chat file", "", 4, false}
	duplicate := pdf
	duplicate.key = chat.key
	wrongKey := pdf
	wrongKey.key += "\n"
	wrongHash := pdf
	wrongHash.hash = ""
	wrongSize := asset
	wrongSize.size = 2<<20 + 1
	for _, tc := range []struct {
		name  string
		refs  []objectRef
		files map[string]string
		want  string
	}{
		{name: "empty"},
		{"all object kinds", []objectRef{chat, pdf, asset, expired}, map[string]string{
			chat.key: "text", pdf.key: "original", asset.key: "image", expired.key: "text",
		}, ""},
		{"expired pending chat may be absent", []objectRef{expired}, nil, ""},
		{"missing required chat", []objectRef{chat}, nil, "missing staged chat file"},
		{"missing PDF source", []objectRef{pdf}, nil, "missing staged PDF source"},
		{"missing PDF asset", []objectRef{asset}, nil, "missing staged PDF asset"},
		{"wrong stored chat length", []objectRef{chat}, map[string]string{chat.key: "bad"}, "size does not match"},
		{"wrong expired pending chat length", []objectRef{expired}, map[string]string{expired.key: "longer"}, "size does not match"},
		{"same-size wrong PDF", []objectRef{pdf}, map[string]string{pdf.key: "modified"}, "SHA256 does not match"},
		{"same-size wrong asset", []objectRef{asset}, map[string]string{asset.key: "other"}, "SHA256 does not match"},
		{"unreferenced objects permitted", nil, map[string]string{chat.key: "text", pdf.key: ""}, ""},
		{"cross-table duplicate", []objectRef{chat, duplicate}, map[string]string{chat.key: "text"}, "duplicate"},
		{"invalid DB key", []objectRef{wrongKey}, nil, "invalid staging private object metadata"},
		{"missing PDF digest", []objectRef{wrongHash}, nil, "invalid staging private object metadata"},
		{"invalid PDF asset length", []objectRef{wrongSize}, nil, "invalid staging private object metadata"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := privateObjectsDir(t)
			for key, data := range tc.files {
				writeTestFile(t, filepath.Join(dir, key), []byte(data))
			}
			err := verifyStagedObjects(t.Context(), dir, &objectRows{refs: tc.refs})
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestVerifyStagedObjectsRejectsNonStoragePaths(t *testing.T) {
	key := strings.Repeat("a", 64)
	for _, name := range []string{"root symlink", "public root", "object symlink", "object directory", "public file", "uppercase key", "key suffix"} {
		t.Run(name, func(t *testing.T) {
			dir := privateObjectsDir(t)
			outside := privateObjectsDir(t)
			target := filepath.Join(outside, key)
			writeTestFile(t, target, []byte("text"))
			object := filepath.Join(dir, key)
			var err error
			switch name {
			case "root symlink":
				dir = filepath.Join(dir, "link")
				err = os.Symlink(outside, dir)
			case "public root":
				err = os.Chmod(dir, 0755)
			case "object symlink":
				err = os.Symlink(target, object)
			case "object directory":
				err = os.Mkdir(object, 0700)
			case "public file":
				writeTestFile(t, object, []byte("text"))
				err = os.Chmod(object, 0644)
			case "uppercase key":
				writeTestFile(t, filepath.Join(dir, strings.ToUpper(key)), []byte("text"))
			case "key suffix":
				writeTestFile(t, object+"\n", []byte("text"))
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := verifyStagedObjects(t.Context(), dir, &objectRows{}); err == nil {
				t.Fatal("invalid objects layout accepted")
			}
			assertContent(t, target, "text")
		})
	}
}

func TestVerifyStagedObjectsRejectsIncompleteMetadataRead(t *testing.T) {
	rows := &objectRows{err: errors.New("private driver error")}
	err := verifyStagedObjects(t.Context(), privateObjectsDir(t), rows)
	if err == nil || err.Error() != "cannot read staging private object metadata" {
		t.Fatalf("unexpected error: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := verifyStagedObjects(ctx, privateObjectsDir(t), &objectRows{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected cancellation result: %v", err)
	}
}

func TestValidManifestDoesNotProveStagedObjectConsistency(t *testing.T) {
	bundle := bundleFor(t, zipBytes(t, tarBytes(t, testEntry{name: "objects/", kind: tar.TypeDir})))
	dest := filepath.Join(t.TempDir(), "stage")
	if err := Stage(bundle, dest); err != nil {
		t.Fatalf("valid empty archive did not pass manifest/staging: %v", err)
	}
	ref := objectRef{strings.Repeat("a", 64), "PDF source", strings.Repeat("b", 64), 8, true}
	err := verifyStagedObjects(t.Context(), filepath.Join(dest, "objects"), &objectRows{refs: []objectRef{ref}})
	if err == nil || err.Error() != "missing staged PDF source object" {
		t.Fatalf("unexpected consistency result: %v", err)
	}
}

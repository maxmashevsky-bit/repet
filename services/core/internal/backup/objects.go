package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/chatfiles"
	"tutor-platform/services/core/internal/pdfextract"
)

var stagedObjectKey = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Expired unattached chat rows can outlive filesystem deletion (which precedes
// the SQL commit), but any bytes still present must match their recorded size.
// Attached files and all PDF rows remain references regardless of visibility
// or workflow state. Chat source_hash describes the pre-normalization upload.
const stagedObjectReferences = `
select key, kind, bytes, sha256, required
from (
    select object_key as key, 'chat file' as kind, size_bytes as bytes, '' as sha256,
           (attached_at is not null or expires_at > statement_timestamp()) as required
    from public.chat_files
    union all
    select source_key, 'PDF source', source_bytes, sha256, true from public.pdf_imports
    union all
    select object_key, 'PDF asset', bytes, sha256, true from public.pdf_assets
) refs
order by key collate "C"`

func verifyStagedObjects(ctx context.Context, directory string, refs pgx.Rows) error {
	root, err := openStagedObjects(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := verifyStagedObjectEntries(ctx, root); err != nil {
		return err
	}
	var previous string
	for refs.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var key, kind, hash string
		var size int64
		var required bool
		if err := refs.Scan(&key, &kind, &size, &hash, &required); err != nil ||
			!stagedObjectKey.MatchString(key) || !validObjectMetadata(kind, size, hash, required) {
			return errors.New("invalid staging private object metadata")
		}
		if key == previous {
			return errors.New("duplicate staging private object reference")
		}
		previous = key
		if err := verifyObject(root, key, kind, size, hash, required); err != nil {
			return err
		}
	}
	if refs.Err() != nil {
		return errors.New("cannot read staging private object metadata")
	}
	return ctx.Err()
}

func validObjectMetadata(kind string, size int64, hash string, required bool) bool {
	if size < 1 {
		return false
	}
	switch kind {
	case "chat file":
		return size <= chatfiles.MaxBytes && hash == ""
	case "PDF source":
		return required && size <= pdfextract.MaxPDFBytes && stagedObjectKey.MatchString(hash)
	case "PDF asset":
		return required && size <= 2<<20 && stagedObjectKey.MatchString(hash)
	default:
		return false
	}
}

func openStagedObjects(directory string) (*os.Root, error) {
	invalid := errors.New("staged objects root must be a private non-symlink directory")
	if directory == "" {
		return nil, invalid
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, invalid
	}
	parent, err := os.OpenRoot(filepath.Dir(absolute))
	if err != nil {
		return nil, invalid
	}
	defer parent.Close()
	name := filepath.Base(absolute)
	before, err := parent.Lstat(name)
	if err != nil || !before.IsDir() || before.Mode().Perm()&0077 != 0 {
		return nil, invalid
	}
	root, err := parent.OpenRoot(name)
	if err != nil {
		return nil, invalid
	}
	opened, statErr := root.Stat(".")
	after, lstatErr := parent.Lstat(name)
	if statErr != nil || lstatErr != nil || !os.SameFile(before, opened) ||
		!after.IsDir() || !os.SameFile(opened, after) || after.Mode().Perm()&0077 != 0 {
		return nil, errors.Join(invalid, root.Close())
	}
	return root, nil
}

// Put precedes the SQL commit, so a crash can leave partial or unreferenced
// files. They cannot be served without a DB reference but must use safe paths.
func verifyStagedObjectEntries(ctx context.Context, root *os.Root) error {
	dir, err := root.Open(".")
	if err != nil {
		return errors.New("cannot list staged private objects")
	}
	defer dir.Close()
	count := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := dir.ReadDir(256)
		count += len(entries)
		if count > MaxFiles {
			return errors.New("staged private object count limit exceeded")
		}
		for _, entry := range entries {
			if !stagedObjectKey.MatchString(entry.Name()) {
				return errors.New("invalid staged private object key")
			}
			info, err := root.Lstat(entry.Name())
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
				return errors.New("staged private object must be a private regular non-symlink file")
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errors.New("cannot list staged private objects")
		}
	}
}

func verifyObject(root *os.Root, key, kind string, size int64, hash string, required bool) error {
	file, err := openRegular(root, key)
	if errors.Is(err, os.ErrNotExist) {
		if required {
			return fmt.Errorf("missing staged %s object", kind)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot open staged %s object as a regular non-symlink file", kind)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("cannot verify private permissions for staged %s object", kind)
	}
	if info.Size() != size {
		return fmt.Errorf("staged %s object size does not match database", kind)
	}
	if hash != "" {
		got, err := fileHash(file)
		if err != nil || got != hash {
			return fmt.Errorf("staged %s object SHA256 does not match database or cannot be read", kind)
		}
	}
	return nil
}

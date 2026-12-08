package backup

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	MaxTotalBytes int64 = 20 << 30
	MaxFileBytes  int64 = 64 << 20
	MaxFiles            = 100000
	maxPadding    int64 = 1 << 20
	maxPathBytes        = 4096
)

type limits struct {
	total, file, padding int64
	files                int
}

var archiveLimits = limits{MaxTotalBytes, MaxFileBytes, maxPadding, MaxFiles}

// Stage creates destination itself; destination/objects is the extracted tree.
// The caller must keep its parent private and must not modify bundle concurrently.
func Stage(bundle, destination string) error {
	return StageVerified(bundle, destination, ManifestTrust{AllowLegacy: true})
}

func StageVerified(bundle, destination string, trust ManifestTrust) error {
	root, err := os.OpenRoot(bundle)
	if err != nil {
		return err
	}
	defer root.Close()
	manifestFile, err := openRegular(root, "manifest.json")
	if err != nil {
		return err
	}
	defer manifestFile.Close()
	want, err := readManifest(manifestFile)
	if err != nil {
		return err
	}
	if err := trust.verify(want); err != nil {
		return err
	}
	db, err := openRegular(root, "database.dump")
	if err != nil {
		return err
	}
	defer db.Close()
	objects, err := openRegular(root, "objects.tar.gz")
	if err != nil {
		return err
	}
	defer objects.Close()
	got, err := manifestForFiles(db, objects)
	if err != nil {
		return err
	}
	if got.DatabaseSHA256 != want.DatabaseSHA256 || got.ObjectsSHA256 != want.ObjectsSHA256 {
		return errors.New("bundle SHA256 does not match manifest.json")
	}
	if _, err := objects.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return stageObjects(objects, destination, want.ObjectsSHA256)
}

// StageStream reads manifest.json, database.dump and objects.tar.gz in order.
// The caller must discard databaseOut unless this operation succeeds.
func StageStream(input io.Reader, manifestBytes, databaseBytes int64, destination string, databaseOut io.Writer) error {
	return StageVerifiedStream(input, manifestBytes, databaseBytes, destination, databaseOut, ManifestTrust{AllowLegacy: true})
}

func StageVerifiedStream(input io.Reader, manifestBytes, databaseBytes int64, destination string, databaseOut io.Writer, trust ManifestTrust) error {
	want, err := readVerifiedStreamDatabase(input, manifestBytes, databaseBytes, databaseOut, trust)
	if err != nil {
		return err
	}
	return stageObjects(input, destination, want.ObjectsSHA256)
}

// VerifySignedStream validates a complete signed bundle without staging any data.
func VerifySignedStream(input io.Reader, manifestBytes, databaseBytes int64, key []byte) error {
	want, err := readVerifiedStreamDatabase(input, manifestBytes, databaseBytes, io.Discard, ManifestTrust{Key: key})
	if err != nil {
		return err
	}
	return verifyObjects(input, nil, want.ObjectsSHA256)
}

func readVerifiedStreamDatabase(input io.Reader, manifestBytes, databaseBytes int64, databaseOut io.Writer, trust ManifestTrust) (Manifest, error) {
	if manifestBytes < 1 || manifestBytes > maxManifestBytes {
		return Manifest{}, errors.New("manifest.json exceeds size limit or is empty")
	}
	manifestInput := &io.LimitedReader{R: input, N: manifestBytes}
	want, err := readManifest(manifestInput)
	if err != nil {
		return Manifest{}, err
	}
	if manifestInput.N != 0 {
		return Manifest{}, errors.New("truncated manifest.json")
	}
	if err := trust.verify(want); err != nil {
		return Manifest{}, err
	}
	dbHash, err := streamDatabase(input, databaseBytes, databaseOut)
	if err != nil {
		return Manifest{}, err
	}
	if dbHash != want.DatabaseSHA256 {
		return Manifest{}, errors.New("database.dump SHA256 does not match manifest.json")
	}
	return want, nil
}

func stageObjects(objects io.Reader, destination, wantHash string) (err error) {
	if destination == "" || filepath.Base(destination) == "." || filepath.Clean(destination) == string(filepath.Separator) {
		return errors.New("destination must name a new staging directory")
	}
	parent, err := os.OpenRoot(filepath.Dir(destination))
	if err != nil {
		return err
	}
	defer parent.Close()
	parentInfo, err := parent.Stat(".")
	if err != nil {
		return err
	}
	if parentInfo.Mode().Perm()&0022 != 0 {
		return errors.New("staging parent must not be writable by group or others")
	}
	name := filepath.Base(destination)
	if err := parent.Mkdir(name, 0700); err != nil {
		return fmt.Errorf("create new staging directory: %w", err)
	}
	identity, err := parent.Lstat(name)
	if err != nil || !identity.IsDir() {
		return errors.Join(errors.New("cannot identify new staging directory"), parent.Remove(name))
	}
	stage, err := parent.OpenRoot(name)
	if err != nil {
		// Remove is deliberately non-recursive if opening the new root failed.
		return errors.Join(err, parent.Remove(name))
	}
	defer stage.Close()
	opened, err := stage.Stat(".")
	if err != nil || !os.SameFile(identity, opened) {
		return errors.Join(errors.New("staging directory changed while opening"), parent.Remove(name))
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, removeOwnedStage(parent, stage, name, identity))
		}
	}()
	if err := stage.Chmod(".", 0700); err != nil {
		return err
	}
	if err := verifyObjects(objects, stage, wantHash); err != nil {
		return err
	}
	committed = true
	return nil
}

func verifyObjects(objects io.Reader, root *os.Root, wantHash string) error {
	got, err := streamObjects(objects, root)
	if err != nil {
		return err
	}
	if got != wantHash {
		return errors.New("objects.tar.gz SHA256 does not match manifest.json")
	}
	return nil
}

func removeOwnedStage(parent, stage *os.Root, name string, identity os.FileInfo) error {
	dir, err := stage.Open(".")
	if err != nil {
		return err
	}
	entries, err := dir.ReadDir(-1)
	cleanup := dir.Close()
	if err != nil {
		return errors.Join(err, cleanup)
	}
	for _, entry := range entries {
		cleanup = errors.Join(cleanup, stage.RemoveAll(entry.Name()))
	}
	current, err := parent.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return cleanup
	}
	if err != nil {
		return errors.Join(cleanup, err)
	}
	if !os.SameFile(current, identity) {
		return errors.Join(cleanup, errors.New("staging directory was replaced; not removing replacement"))
	}
	return errors.Join(cleanup, parent.Remove(name))
}

func extract(source io.Reader, root *os.Root, limit limits) error {
	compressed := bufio.NewReader(source)
	gz, err := gzip.NewReader(compressed)
	if err != nil {
		return err
	}
	defer gz.Close()
	// A second gzip member or any compressed trailing bytes are not a tar bundle.
	gz.Multistream(false)
	budget := &io.LimitedReader{R: gz, N: limit.total + 2*int64(limit.files)*maxPathBytes + limit.padding + 1024 + 1}
	buffer := bufio.NewReaderSize(budget, 2048)
	counted := &countingReader{reader: buffer}
	tr := tar.NewReader(counted)
	seenFiles := make(map[string]bool)
	seenDirs := make(map[string]bool)
	var total int64
	entries := 0
	hasObjects := false
	for {
		// archive/tar accepts EOF without end records. Require both zero records.
		padding := int((512 - counted.n%512) % 512)
		peek, _ := buffer.Peek(padding + 1024)
		end := len(peek) >= padding+512 && allZero(peek[padding:padding+512])
		if end && (len(peek) < padding+1024 || !allZero(peek[padding+512:padding+1024])) {
			return errors.New("incomplete tar end records")
		}
		header, err := tr.Next()
		if err == io.EOF {
			if !end {
				return errors.New("missing tar end records")
			}
			break
		}
		if err != nil {
			return err
		}
		entries++
		if entries > 2*limit.files+1 {
			return errors.New("archive entry count limit exceeded")
		}
		if header.Typeflag != tar.TypeDir && header.Typeflag != tar.TypeReg {
			return errors.New("only directories and regular files are allowed")
		}
		if len(header.PAXRecords) != 0 || header.Linkname != "" {
			return errors.New("archive extensions and link targets are not allowed")
		}
		name, err := objectPath(header.Name, header.Typeflag == tar.TypeDir)
		if err != nil {
			return err
		}
		if header.Typeflag == tar.TypeDir {
			if header.Size != 0 {
				return errors.New("directory has nonzero size")
			}
			if name == "." {
				continue
			}
			if err := privateDirs(root, name, seenDirs, seenFiles, limit.files); err != nil {
				return err
			}
			hasObjects = true
			continue
		}
		if seenFiles[name] || seenDirs[name] {
			return errors.New("duplicate path or file/directory conflict")
		}
		if len(seenFiles) >= limit.files {
			return errors.New("archive file count limit exceeded")
		}
		seenFiles[name] = true
		if header.Size < 0 || header.Size > limit.file || header.Size > limit.total-total {
			return errors.New("archive size limit exceeded")
		}
		if err := privateDirs(root, path.Dir(name), seenDirs, seenFiles, limit.files); err != nil {
			return err
		}
		if root == nil {
			if _, err := io.CopyN(io.Discard, tr, header.Size); err != nil {
				return err
			}
			total += header.Size
			hasObjects = true
			continue
		}
		f, err := root.OpenFile(filepath.FromSlash(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		if err := f.Chmod(0600); err != nil {
			return errors.Join(err, f.Close())
		}
		n, copyErr := io.CopyN(f, tr, header.Size)
		closeErr := f.Close()
		if err := errors.Join(copyErr, closeErr); err != nil {
			return err
		}
		total += n
		hasObjects = true
	}
	if !hasObjects {
		return errors.New("archive must contain the objects directory")
	}
	// Draining through EOF checks gzip CRC/ISIZE even after tar's end markers.
	var tail int64
	var chunk [32 * 1024]byte
	for {
		n, err := buffer.Read(chunk[:])
		tail += int64(n)
		if tail > limit.padding || budget.N == 0 {
			return errors.New("archive trailing padding or stream limit exceeded")
		}
		if !allZero(chunk[:n]) {
			return errors.New("nonzero data after tar end records")
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if _, err := compressed.ReadByte(); err != io.EOF {
		return errors.New("trailing bytes or gzip members after archive")
	}
	return nil
}

func privateDirs(root *os.Root, name string, seen, files map[string]bool, maximum int) error {
	var current string
	for _, segment := range strings.Split(name, "/") {
		current = path.Join(current, segment)
		if seen[current] {
			continue
		}
		if len(seen) >= maximum {
			return errors.New("archive directory count limit exceeded")
		}
		if files[current] {
			return errors.New("file/directory conflict")
		}
		seen[current] = true
		if root == nil {
			continue
		}
		if err := root.Mkdir(filepath.FromSlash(current), 0700); err != nil {
			return err
		}
		dir, err := root.Open(filepath.FromSlash(current))
		if err != nil {
			return err
		}
		chmodErr := dir.Chmod(0700)
		closeErr := dir.Close()
		if err := errors.Join(chmodErr, closeErr); err != nil {
			return err
		}
	}
	return nil
}

func objectPath(name string, directory bool) (string, error) {
	if name == "" || len(name) > maxPathBytes || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\\x00") {
		return "", errors.New("invalid archive path")
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == ".." {
			return "", errors.New("parent path segments are forbidden")
		}
	}
	name = strings.TrimPrefix(name, "./")
	if directory {
		name = strings.TrimSuffix(name, "/")
		if name == "" || name == "." {
			return ".", nil
		}
	}
	if name != path.Clean(name) || name != "objects" && !strings.HasPrefix(name, "objects/") || name == "objects" && !directory {
		return "", errors.New("archive path must be within objects/")
	}
	return name, nil
}

func allZero(data []byte) bool {
	for _, b := range data {
		if b != 0 {
			return false
		}
	}
	return true
}

type countingReader struct {
	reader io.Reader
	n      int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.n += int64(n)
	return n, err
}

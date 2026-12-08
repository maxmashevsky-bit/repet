// Package backup validates backup bundles and prepares isolated restore staging.
package backup

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

const maxManifestBytes = 4096
const maxDatabaseBytes int64 = 64 << 30

type Manifest struct {
	Format         int    `json:"format"`
	DatabaseSHA256 string `json:"database_sha256"`
	ObjectsSHA256  string `json:"objects_sha256"`
	Authentication string `json:"hmac_sha256,omitempty"`
}

// StreamManifest consumes database.dump followed by objects.tar.gz. Validating the
// archive here prevents publishing a backup that the restore limits would reject.
func StreamManifest(input io.Reader, databaseBytes int64) (Manifest, error) {
	dbHash, err := streamDatabase(input, databaseBytes, io.Discard)
	if err != nil {
		return Manifest{}, err
	}
	objectsHash, err := streamObjects(input, nil)
	if err != nil {
		return Manifest{}, err
	}
	return Manifest{Format: 1, DatabaseSHA256: dbHash, ObjectsSHA256: objectsHash}, nil
}

func streamDatabase(input io.Reader, size int64, dst io.Writer) (string, error) {
	var signature [5]byte
	if size < int64(len(signature)) || size > maxDatabaseBytes {
		return "", errors.New("database.dump exceeds size limit or is too short")
	}
	if _, err := io.ReadFull(input, signature[:]); err != nil || string(signature[:]) != "PGDMP" {
		return "", errors.New("database.dump is not a PostgreSQL custom-format dump (PGDMP)")
	}
	hash := sha256.New()
	w := io.MultiWriter(hash, dst)
	if _, err := w.Write(signature[:]); err != nil {
		return "", err
	}
	if _, err := io.CopyN(w, input, size-int64(len(signature))); err != nil {
		return "", fmt.Errorf("copy database.dump: %w", err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func streamObjects(input io.Reader, root *os.Root) (string, error) {
	hash := sha256.New()
	if err := extract(io.TeeReader(input, hash), root, archiveLimits); err != nil {
		return "", fmt.Errorf("objects archive: %w", err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// CreateManifest reads only the two fixed bundle payload names. It never writes.
func CreateManifest(bundle string) (Manifest, error) {
	root, err := os.OpenRoot(bundle)
	if err != nil {
		return Manifest{}, err
	}
	defer root.Close()
	db, err := openRegular(root, "database.dump")
	if err != nil {
		return Manifest{}, err
	}
	defer db.Close()
	objects, err := openRegular(root, "objects.tar.gz")
	if err != nil {
		return Manifest{}, err
	}
	defer objects.Close()
	return manifestForFiles(db, objects)
}

func manifestForFiles(db, objects *os.File) (Manifest, error) {
	var signature [5]byte
	if _, err := io.ReadFull(db, signature[:]); err != nil || string(signature[:]) != "PGDMP" {
		return Manifest{}, errors.New("database.dump is not a PostgreSQL custom-format dump (PGDMP)")
	}
	databaseHash, err := fileHash(db)
	if err != nil {
		return Manifest{}, fmt.Errorf("hash database.dump: %w", err)
	}
	objectsHash, err := fileHash(objects)
	if err != nil {
		return Manifest{}, fmt.Errorf("hash objects.tar.gz: %w", err)
	}
	return Manifest{Format: 1, DatabaseSHA256: databaseHash, ObjectsSHA256: objectsHash}, nil
}

// ReadSigningKey reads a base64 key line without exposing the key in process arguments.
func ReadSigningKey(input io.Reader) ([]byte, error) {
	var line [45]byte
	if _, err := io.ReadFull(input, line[:]); err != nil || line[44] != '\n' {
		return nil, errors.New("backup signing key must be a base64-encoded 32-byte key followed by a newline")
	}
	key, err := base64.StdEncoding.Strict().DecodeString(string(line[:44]))
	if err != nil || len(key) != 32 {
		return nil, errors.New("invalid backup signing key")
	}
	return key, nil
}

func (m Manifest) Signed(key []byte) Manifest {
	m.Format = 2
	m.Authentication = m.signature(key)
	return m
}

func (m Manifest) signature(key []byte) string {
	return authenticatePayload(key, "repet-backup-manifest-v2", []byte(m.DatabaseSHA256+"\n"+m.ObjectsSHA256))
}

func authenticatePayload(key []byte, context string, payload []byte) string {
	mac := hmac.New(sha256.New, key)
	_, _ = io.WriteString(mac, context+"\n")
	_, _ = mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// ManifestTrust checks the independently provisioned signing key before a restore
// reads the dump payload. Legacy format 1 is accepted only by explicit opt-in.
type ManifestTrust struct {
	Key         []byte
	AllowLegacy bool
}

func (t ManifestTrust) verify(m Manifest) error {
	if m.Format == 1 {
		if t.AllowLegacy {
			return nil
		}
		return errors.New("unsigned format 1 backup requires explicit legacy restore")
	}
	if len(t.Key) != 32 || !hmac.Equal([]byte(m.Authentication), []byte(m.signature(t.Key))) {
		return errors.New("backup manifest authentication failed")
	}
	return nil
}

func openRegular(root *os.Root, name string) (*os.File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular non-symlink file", name)
	}
	// Nonblocking/no-follow also closes the lstat/open race for links and FIFOs.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, errors.Join(fmt.Errorf("%s changed or is not a regular file", name), f.Close())
	}
	return f, nil
}

func fileHash(f *os.File) (string, error) {
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	hash := sha256.New()
	if _, err := io.CopyN(hash, f, info.Size()); err != nil {
		return "", err
	}
	var extra [1]byte
	n, err := f.Read(extra[:])
	if n != 0 || err != io.EOF {
		return "", errors.New("bundle file grew while hashing")
	}
	after, err := f.Stat()
	if err != nil {
		return "", err
	}
	if info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return "", errors.New("bundle file changed while hashing")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func readManifest(r io.Reader) (Manifest, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxManifestBytes+1))
	if err != nil || len(data) > maxManifestBytes {
		return Manifest{}, errors.New("manifest.json exceeds size limit or cannot be read")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	first, err := dec.Token()
	if err != nil || first != json.Delim('{') {
		return Manifest{}, errors.New("manifest.json must be an object")
	}
	var out Manifest
	seen := make(map[string]bool)
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return Manifest{}, errors.New("invalid manifest.json")
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return Manifest{}, errors.New("invalid or duplicate manifest field")
		}
		seen[key] = true
		switch key {
		case "format":
			err = dec.Decode(&out.Format)
		case "database_sha256":
			err = dec.Decode(&out.DatabaseSHA256)
		case "objects_sha256":
			err = dec.Decode(&out.ObjectsSHA256)
		case "hmac_sha256":
			err = dec.Decode(&out.Authentication)
		default:
			return Manifest{}, errors.New("unknown manifest field")
		}
		if err != nil {
			return Manifest{}, errors.New("invalid manifest field type")
		}
	}
	if _, err := dec.Token(); err != nil {
		return Manifest{}, errors.New("invalid manifest.json ending")
	}
	if _, err := dec.Token(); err != io.EOF {
		return Manifest{}, errors.New("trailing manifest.json content")
	}
	validUnsigned := out.Format == 1 && len(seen) == 3
	validSigned := out.Format == 2 && len(seen) == 4 && validHash(out.Authentication)
	if !validHash(out.DatabaseSHA256) || !validHash(out.ObjectsSHA256) || (!validUnsigned && !validSigned) {
		return Manifest{}, errors.New("manifest requires supported format and valid lowercase SHA256 values")
	}
	return out, nil
}

func validHash(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && hex.EncodeToString(decoded) == value
}

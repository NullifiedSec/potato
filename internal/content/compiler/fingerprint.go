package compiler

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"

	"github.com/NullifiedSec/potato/internal/content"
)

// Fingerprint conservatively hashes public-capable source trees. Draft-like
// entries contribute validated metadata only; their bodies/media are not read.
// Unused regular files may cause extra invalidation, never stale public output.
func Fingerprint(root string) (string, error)            { return fingerprint(root, "") }
func ArticleFingerprint(root, id string) (string, error) { return fingerprint(root, id) }
func fingerprint(root, only string) (string, error) {
	h := sha256.New()
	dirs, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	found := only == ""
	for _, dir := range dirs {
		if only != "" && dir.Name() != only {
			continue
		}
		found = true
		if !dir.IsDir() {
			return "", fmt.Errorf("unexpected content entry %q", dir.Name())
		}
		base := filepath.Join(root, dir.Name())
		metadata := filepath.Join(base, "metadata.json")
		m, err := readMetadata(metadata, dir.Name())
		if err != nil {
			return "", err
		}
		if err = hashFile(h, root, metadata); err != nil {
			return "", err
		}
		switch m.Status {
		case content.Draft, content.Preview, content.Archived, content.Expired:
			continue
		}
		held := map[string]bool{}
		for _, l := range m.Locales {
			if localeHeld(l) {
				held[filepath.Join(base, l.Source)] = true
			}
		}
		if len(held) == len(m.Locales) {
			continue
		}
		err = filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if path == metadata || held[path] {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			hashField(h, []byte(filepath.ToSlash(rel)))
			hashField(h, []byte(d.Type().String()))
			if d.IsDir() {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				target, err := os.Readlink(path)
				if err != nil {
					return err
				}
				hashField(h, []byte(target))
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			return hashFile(h, root, path)
		})
		if err != nil {
			return "", err
		}
	}
	if !found {
		return "", fmt.Errorf("article not found")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func hashField(h hash.Hash, b []byte) {
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], uint64(len(b)))
	h.Write(n[:])
	h.Write(b)
}
func hashFile(h hash.Hash, root, path string) error {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("not regular: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	digest := sha256.New()
	if _, err = io.Copy(digest, f); err != nil {
		return err
	}
	hashField(h, []byte(filepath.ToSlash(rel)))
	hashField(h, digest.Sum(nil))
	return nil
}

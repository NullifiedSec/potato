package compiler

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NullifiedSec/potato/internal/content"
)

// Plan is a metadata-only projection, with an explicit clock. It does not
// release, compile, deploy, or read draft bodies.
type PublicationPlan struct {
	At           time.Time         `json:"at"`
	Next         *time.Time        `json:"nextTransition,omitempty"`
	Translations []TranslationPlan `json:"translations"`
}
type TranslationPlan struct {
	ID     string         `json:"id"`
	Locale string         `json:"locale"`
	State  string         `json:"state"`
	Window content.Window `json:"window"`
}

func PlanPublication(root string, at time.Time) (PublicationPlan, error) {
	p := PublicationPlan{At: at.UTC(), Translations: []TranslationPlan{}}
	items, err := ListArticles(root)
	if err != nil {
		return p, err
	}
	for _, m := range items {
		locales := make([]string, 0, len(m.Locales))
		for l := range m.Locales {
			locales = append(locales, l)
		}
		sort.Strings(locales)
		for _, locale := range locales {
			l := m.Locales[locale]
			w := effectiveWindow(m.Publication, l)
			state := string(m.Status)
			switch {
			case localeHeld(l):
				state = "held"
			case m.Status == content.Published || m.Status == content.Scheduled || m.Status == content.Unlisted:
				switch {
				case w.ExpireAt != nil && !at.Before(*w.ExpireAt):
					state = "expired"
				case w.PublishAt != nil && at.Before(*w.PublishAt):
					state = "pending"
				default:
					if m.Status == content.Unlisted {
						state = "unlisted"
					} else {
						state = "visible"
					}
				}
				for _, event := range []*time.Time{w.PublishAt, w.ExpireAt} {
					if event != nil && event.After(at) && (p.Next == nil || event.Before(*p.Next)) {
						v := event.UTC()
						p.Next = &v
					}
				}
			}
			p.Translations = append(p.Translations, TranslationPlan{m.ID, locale, state, w})
		}
	}
	return p, nil
}

// Revisions deliberately capture metadata only. They are private immutable
// snapshots, not an audit log of all edits or backups of article bodies.
type Revision struct {
	SHA256   string   `json:"sha256"`
	Metadata Metadata `json:"metadata"`
}

func revisionDir(root, dir string, create bool) (string, error) {
	source, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return "", err
	}
	target, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(target))
	if err != nil {
		return "", err
	}
	target = filepath.Join(parent, filepath.Base(target))
	rel, err := filepath.Rel(source, target)
	if err != nil {
		return "", err
	}
	if rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("revision directory must be outside source tree")
	}
	if create {
		if err = os.Mkdir(target, 0700); err != nil && !os.IsExist(err) {
			return "", err
		}
	}
	info, err := os.Lstat(target)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", fmt.Errorf("revision directory must be private and not a symlink")
	}
	return target, nil
}
func SaveRevision(root, id, dir string) (Revision, error) {
	var out Revision
	err := withArticleLock(root, func() error {
		m, err := ReadArticle(root, id)
		if err != nil {
			return err
		}
		raw, err := metadataBytes(m)
		if err != nil {
			return err
		}
		if len(raw) > maxSourceBytes {
			return fmt.Errorf("canonical revision exceeds metadata size limit")
		}
		target, err := revisionDir(root, dir, true)
		if err != nil {
			return err
		}
		sum := fmt.Sprintf("%x", sha256.Sum256(raw))
		name := filepath.Join(target, id+"-"+sum+".json")
		f, err := os.CreateTemp(target, ".revision-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		defer f.Close()
		if _, err = f.Write(raw); err != nil {
			return err
		}
		if err = f.Sync(); err != nil {
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
		if err = os.Link(f.Name(), name); err != nil {
			if !os.IsExist(err) {
				return err
			}
			existing, err := readRevision(name, id, sum)
			if err != nil {
				return err
			}
			out = existing
			return nil
		}
		out = Revision{sum, m}
		return nil
	})
	return out, err
}
func readRevision(path, id, digest string) (Revision, error) {
	var out Revision
	info, err := os.Lstat(path)
	if err != nil {
		return out, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return out, fmt.Errorf("revision file must be private regular file")
	}
	raw, err := readRegular(path)
	if err != nil {
		return out, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != digest {
		return out, fmt.Errorf("revision digest mismatch")
	}
	m, err := readMetadata(path, id)
	if err != nil {
		return out, err
	}
	canonical, err := metadataBytes(m)
	if err != nil || string(canonical) != string(raw) {
		return out, fmt.Errorf("noncanonical or changing revision")
	}
	return Revision{digest, m}, nil
}
func ListRevisions(root, id, dir string) ([]Revision, error) {
	if _, err := articleDir(root, id); err != nil {
		return nil, err
	}
	target, err := revisionDir(root, dir, false)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return nil, err
	}
	out := []Revision{}
	prefix := id + "-"
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".json") {
			continue
		}
		digest := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".json")
		// Another slug may share the prefix; only exact digest filenames belong here.
		if len(digest) != 64 {
			continue
		}
		if _, err = hex.DecodeString(digest); err != nil || strings.ToLower(digest) != digest {
			continue
		}
		v, err := readRevision(filepath.Join(target, name), id, digest)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

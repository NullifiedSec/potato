package compiler

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullifiedSec/potato/internal/content"
)

func articleDir(root, id string) (string, error) {
	if len(id) > 100 || !slugPattern.MatchString(id) {
		return "", fmt.Errorf("invalid article slug")
	}
	info, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("content root must be a real directory")
	}
	return filepath.Join(root, id), nil
}
func ReadArticle(root, id string) (Metadata, error) {
	dir, err := articleDir(root, id)
	if err != nil {
		return Metadata{}, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return Metadata{}, err
	}
	if !info.IsDir() {
		return Metadata{}, fmt.Errorf("article must be a real directory")
	}
	return readMetadata(filepath.Join(dir, "metadata.json"), id)
}
func ListArticles(root string) ([]Metadata, error) {
	dirs, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var result []Metadata
	for _, d := range dirs {
		m, err := ReadArticle(root, d.Name())
		if err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, nil
}
func newFile(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(path)
		if err != nil {
			return err
		}
		return closeErr
	}
	return nil
}
func metadataBytes(m Metadata) ([]byte, error) {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Cooperative CLI edits use an exclusive lock outside the content tree.
// Direct concurrent editor changes remain unsupported; compare old bytes
// immediately before replacement to catch ordinary conflicting edits.
func withArticleLock(root string, fn func() error) error {
	path := root + ".edit-lock"
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("content edit lock: %w", err)
	}
	defer os.Remove(path)
	if err = f.Close(); err != nil {
		return err
	}
	return fn()
}
func NewArticle(root, id, locale, title, author string) error {
	return withArticleLock(root, func() error {
		dir, err := articleDir(root, id)
		if err != nil {
			return err
		}
		if _, ok := content.Locale(locale); !ok {
			return fmt.Errorf("unsupported locale")
		}
		if strings.TrimSpace(title) == "" || len(title) > 512 || len(author) > 512 {
			return fmt.Errorf("invalid title or author")
		}
		m := Metadata{ID: id, Author: author, Status: content.Draft, Dialect: "extended", Locales: map[string]LocaleSource{locale: {Source: locale + ".md", Title: title}}}
		data, err := metadataBytes(m)
		if err != nil {
			return err
		}
		if err = os.Mkdir(dir, 0700); err != nil {
			return err
		}
		source := filepath.Join(dir, locale+".md")
		meta := filepath.Join(dir, "metadata.json")
		if err = newFile(source, []byte("\n"), 0600); err != nil {
			_ = os.Remove(dir)
			return err
		}
		if err = newFile(meta, data, 0600); err != nil {
			_ = os.Remove(source)
			_ = os.Remove(dir)
			return err
		}
		return nil
	})
}
func editMetadata(root, id string, fn func(*Metadata, string) (func(), error)) error {
	return withArticleLock(root, func() error {
		dir, err := articleDir(root, id)
		if err != nil {
			return err
		}
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return fmt.Errorf("article must be a real directory")
		}
		path := filepath.Join(dir, "metadata.json")
		old, err := readRegular(path)
		if err != nil {
			return err
		}
		m, err := readMetadata(path, id)
		if err != nil {
			return err
		}
		check, err := readRegular(path)
		if err != nil || string(check) != string(old) {
			return fmt.Errorf("metadata changed during read")
		}
		rollback, err := fn(&m, dir)
		if err != nil {
			return err
		}
		committed := false
		defer func() {
			if !committed && rollback != nil {
				rollback()
			}
		}()
		data, err := metadataBytes(m)
		if err != nil {
			return err
		}
		f, err := os.CreateTemp(dir, ".metadata-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		_, writeErr := f.Write(data)
		closeErr := f.Close()
		if writeErr != nil {
			return writeErr
		}
		if closeErr != nil {
			return closeErr
		}
		if _, err = readMetadata(f.Name(), id); err != nil {
			return err
		}
		current, err := readRegular(path)
		if err != nil {
			return err
		}
		if string(current) != string(old) {
			return fmt.Errorf("metadata changed during edit")
		}
		// Preserve existing source permissions.
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if err = os.Chmod(f.Name(), info.Mode().Perm()); err != nil {
			return err
		}
		if err = os.Rename(f.Name(), path); err != nil {
			return err
		}
		committed = true
		return nil
	})
}
func TranslateArticle(root, id, locale, title string) error {
	return translateArticle(root, id, locale, title, false)
}
func TranslateDraft(root, id, locale, title string) error {
	return translateArticle(root, id, locale, title, true)
}
func translateArticle(root, id, locale, title string, held bool) error {
	return editMetadata(root, id, func(m *Metadata, dir string) (func(), error) {
		// Adding an empty translation to a public article must never publish it.
		if !held && m.Status != content.Draft && m.Status != content.Preview {
			return nil, fmt.Errorf("translation scaffolding requires draft or preview status; edit existing public metadata explicitly")
		}
		if _, ok := content.Locale(locale); !ok {
			return nil, fmt.Errorf("unsupported locale")
		}
		if _, ok := m.Locales[locale]; ok {
			return nil, fmt.Errorf("translation exists")
		}
		if strings.TrimSpace(title) == "" || len(title) > 512 {
			return nil, fmt.Errorf("invalid title")
		}
		source := filepath.Join(dir, sourceName(locale, m.Dialect))
		if err := newFile(source, []byte("\n"), 0600); err != nil {
			return nil, err
		}
		l := LocaleSource{Source: sourceName(locale, m.Dialect), Title: title}
		if held {
			l.Status = content.Draft
		}
		m.Locales[locale] = l
		return func() { _ = os.Remove(source) }, nil
	})
}
func SetPublication(root, id string, status content.Status, start, end *time.Time) error {
	return editMetadata(root, id, func(m *Metadata, dir string) (func(), error) {
		switch status {
		case content.Draft, content.Archived:
			if start != nil || end != nil {
				return nil, fmt.Errorf("draft/archive do not accept publication dates")
			}
		case content.Published, content.Scheduled, content.Unlisted:
			if start == nil {
				return nil, fmt.Errorf("explicit RFC3339 publication date required")
			}
			for locale, l := range m.Locales {
				if localeHeld(l) {
					continue
				}
				data, err := readRegular(filepath.Join(dir, l.Source))
				if err != nil {
					return nil, err
				}
				if strings.TrimSpace(string(data)) == "" {
					return nil, fmt.Errorf("empty translation: %s", l.Source)
				}
				if _, err := previewDocument(*m, l, locale, dir, data); err != nil {
					return nil, err
				}
			}
		default:
			return nil, fmt.Errorf("unsupported publication transition")
		}
		m.Status = status
		m.Publication = content.Window{PublishAt: start, ExpireAt: end}
		return nil, nil
	})
}

// SetLocaleHold edits only the translation override. Releasing a hold
// never widens the article's global state or publication window.
func SetLocaleHold(root, id, locale string, held bool) error {
	return editMetadata(root, id, func(m *Metadata, dir string) (func(), error) {
		l, ok := m.Locales[locale]
		if !ok {
			return nil, fmt.Errorf("translation not found")
		}
		if held {
			l.Status = content.Draft
		} else {
			data, err := readRegular(filepath.Join(dir, l.Source))
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(string(data)) == "" {
				return nil, fmt.Errorf("empty translation: %s", l.Source)
			}
			if _, err = previewDocument(*m, l, locale, dir, data); err != nil {
				return nil, err
			}
			l.Status = ""
		}
		m.Locales[locale] = l
		return nil, nil
	})
}

// Preview compiles exactly one selected source into a local terminal HTML
// document. It does not change metadata or enter the public bundle.
func Preview(root, id, locale string) ([]byte, error) {
	m, err := ReadArticle(root, id)
	if err != nil {
		return nil, err
	}
	l, ok := m.Locales[locale]
	if !ok {
		return nil, fmt.Errorf("translation not found")
	}
	dir, _ := articleDir(root, id)
	source, err := readRegular(filepath.Join(dir, l.Source))
	if err != nil {
		return nil, err
	}
	return previewDocument(m, l, locale, dir, source)
}

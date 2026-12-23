package ssg

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// WriteDir exports packed HTML under dir. The root route becomes
// index.html and /en/blog becomes en/blog/index.html. Gzip sidecars are
// written beside each document unless disabled on the originating Site.
// Every output path is checked so a route cannot escape dir.
func (b *Bundle) WriteDir(dir string) error {
	if b == nil {
		return fmt.Errorf("ssg: nil bundle")
	}
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("ssg: empty output directory")
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("ssg: output directory: %w", err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("ssg: create output directory: %w", err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("ssg: resolve output directory: %w", err)
	}

	for _, route := range b.routes {
		entry := b.entries[route]
		rel, err := diskRel(route)
		if err != nil {
			return err
		}
		if err := writeContained(resolvedRoot, rel, entry.HTML); err != nil {
			return err
		}
		if b.gzipSidecars {
			if err := writeContained(resolvedRoot, rel+".gz", entry.Gzip); err != nil {
				return err
			}
		}
	}
	return nil
}

func diskRel(route string) (string, error) {
	normalized, err := normalizeRoute(route)
	if err != nil {
		return "", err
	}
	if normalized == "/" {
		return "index.html", nil
	}
	rel := filepath.FromSlash(strings.TrimPrefix(normalized, "/"))
	rel = filepath.Join(rel, "index.html")
	if rel == "index.html" || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("ssg: route %q maps outside the output directory", route)
	}
	return rel, nil
}

func writeContained(root, rel string, data []byte) error {
	target := filepath.Join(root, rel)
	if err := contain(root, target); err != nil {
		return err
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("ssg: create %s: %w", parent, err)
	}
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return fmt.Errorf("ssg: resolve %s: %w", parent, err)
	}
	resolvedTarget := filepath.Join(resolvedParent, filepath.Base(target))
	if err := contain(root, resolvedTarget); err != nil {
		return err
	}
	if info, err := os.Lstat(resolvedTarget); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("ssg: refusing to write through symlink %s", resolvedTarget)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("ssg: stat %s: %w", resolvedTarget, err)
	}
	if err := os.WriteFile(resolvedTarget, data, 0o644); err != nil {
		return fmt.Errorf("ssg: write %s: %w", resolvedTarget, err)
	}
	return nil
}

func contain(root, target string) error {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return fmt.Errorf("ssg: path containment: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("ssg: path %q escapes output directory", target)
	}
	return nil
}

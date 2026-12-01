package main

import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/content/compiler"
)

func contentCommand(args []string) error {
	fs := flag.NewFlagSet("content", flag.ContinueOnError)
	root := fs.String("root", "content/blogs", "source root (before command)")
	unit := fs.String("unit", "article", "pack checkpoint unit: article or locale (before command)")
	workers := fs.Int("workers", 1, "pack workers: 1..8, 0=auto (before command)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	*root = filepath.Clean(*root)
	args = fs.Args()
	if len(args) == 0 {
		return fmt.Errorf("content commands: list, new, translate, translate-draft, locale-draft, locale-release, serve-preview, plan, revision, history, publish, schedule, unlist, draft, archive, validate, preview, package, pack, verify-pack, verify")
	}
	exact := func(n int) error {
		if len(args) != n {
			return fmt.Errorf("incorrect arguments for content %s; see docs/PUBLISHING.md", args[0])
		}
		return nil
	}
	if *unit != "article" && *unit != "locale" {
		return fmt.Errorf("invalid pack checkpoint unit")
	}
	if args[0] != "pack" && (*workers != 1 || *unit != "article") {
		return fmt.Errorf("--workers and --unit apply only to content pack")
	}
	switch args[0] {
	case "plan":
		if err := exact(2); err != nil {
			return err
		}
		at, err := time.Parse(time.RFC3339, args[1])
		if err != nil {
			return err
		}
		plan, err := compiler.PlanPublication(*root, at)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(plan)
	case "revision", "history":
		if err := exact(3); err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if args[0] == "revision" {
			v, err := compiler.SaveRevision(*root, args[1], args[2])
			if err != nil {
				return err
			}
			return enc.Encode(v)
		}
		v, err := compiler.ListRevisions(*root, args[1], args[2])
		if err != nil {
			return err
		}
		return enc.Encode(v)
	case "list":
		if err := exact(1); err != nil {
			return err
		}
		items, err := compiler.ListArticles(*root)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(items)
	case "new":
		if len(args) != 4 && len(args) != 5 {
			return fmt.Errorf("usage: content new ID LOCALE TITLE [AUTHOR]")
		}
		author := ""
		if len(args) == 5 {
			author = args[4]
		}
		return compiler.NewArticle(*root, args[1], args[2], args[3], author)
	case "translate", "translate-draft":
		if err := exact(4); err != nil {
			return err
		}
		if args[0] == "translate-draft" {
			return compiler.TranslateDraft(*root, args[1], args[2], args[3])
		}
		return compiler.TranslateArticle(*root, args[1], args[2], args[3])
	case "locale-draft", "locale-release":
		if err := exact(3); err != nil {
			return err
		}
		return compiler.SetLocaleHold(*root, args[1], args[2], args[0] == "locale-draft")
	case "serve-preview":
		if err := exact(7); err != nil {
			return fmt.Errorf("usage: content serve-preview ID LOCALE LOOPBACK_ADDRESS PASSWORD_FILE CERT_FILE KEY_FILE")
		}
		return servePreview(*root, args[1], args[2], args[3], args[4], args[5], args[6])
	case "publish", "schedule", "unlist":
		if len(args) != 3 && len(args) != 4 {
			return fmt.Errorf("usage: content %s ID PUBLISH_AT [EXPIRE_AT]", args[0])
		}
		start, err := time.Parse(time.RFC3339, args[2])
		if err != nil {
			return err
		}
		var end *time.Time
		if len(args) == 4 {
			v, err := time.Parse(time.RFC3339, args[3])
			if err != nil {
				return err
			}
			end = &v
		}
		status := content.Published
		if args[0] == "schedule" {
			status = content.Scheduled
		} else if args[0] == "unlist" {
			status = content.Unlisted
		}
		return compiler.SetPublication(*root, args[1], status, &start, end)
	case "draft", "archive":
		if err := exact(2); err != nil {
			return err
		}
		status := content.Draft
		if args[0] == "archive" {
			status = content.Archived
		}
		return compiler.SetPublication(*root, args[1], status, nil, nil)
	case "validate":
		if err := exact(1); err != nil {
			return err
		}
		b, err := compiler.Compile(*root)
		if err != nil {
			return err
		}
		fmt.Printf("Validated %d public-capable locale entries (draft bodies excluded)\n", len(b.Entries))
		return nil
	case "preview":
		if err := exact(3); err != nil {
			return err
		}
		data, err := compiler.Preview(*root, args[1], args[2])
		if err != nil {
			return err
		}
		dir := ".build/previews"
		if err = os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			return fmt.Errorf("preview directory must be private and not a symlink")
		}
		f, err := os.CreateTemp(dir, args[1]+"-"+args[2]+"-*.html")
		if err != nil {
			return err
		}
		name := f.Name()
		if _, err = f.Write(data); err != nil {
			f.Close()
			os.Remove(name)
			return err
		}
		if err = f.Close(); err != nil {
			os.Remove(name)
			return err
		}
		absolute, err := filepath.Abs(name)
		if err != nil {
			return err
		}
		fmt.Println(absolute)
		return nil
	case "pack":
		if len(args) != 3 && len(args) != 4 {
			return fmt.Errorf("usage: content pack OUTPUT CHECKPOINT_DIR [MAX_NEW_UNITS]")
		}
		maxNew := 0
		if len(args) == 4 {
			n, err := strconv.Atoi(args[3])
			if err != nil || n < 1 || n > 10000 {
				return fmt.Errorf("invalid step budget")
			}
			maxNew = n
		}
		return packContentUnits(*root, args[1], args[2], maxNew, *workers, *unit == "locale")
	case "verify-pack":
		if err := exact(3); err != nil {
			return err
		}
		p, err := content.LoadPacked(args[1], args[2])
		if err != nil {
			return err
		}
		defer p.Close()
		fmt.Printf("Verified %d packed entries\n", len(p.Bundle.Entries))
		return nil
	case "package":
		if err := exact(2); err != nil {
			return err
		}
		// Fingerprints bracket compilation; a changing source tree is not stamped.
		mathBefore, err := compiler.MathFingerprint()
		if err != nil {
			return err
		}
		before, err := compiler.Fingerprint(*root)
		if err != nil {
			return err
		}
		b, err := compiler.Compile(*root)
		if err != nil {
			return err
		}
		after, err := compiler.Fingerprint(*root)
		if err != nil {
			return err
		}
		mathAfter, err := compiler.MathFingerprint()
		if err != nil {
			return err
		}
		if before != after || mathBefore != mathAfter {
			return fmt.Errorf("content changed during package compilation")
		}
		p := content.NewPackage(b)
		if err = p.Validate(); err != nil {
			return err
		}
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if len(data) > content.MaxPackageBytes {
			return fmt.Errorf("package exceeds size limit")
		}
		// The package is written to a temporary private file, then published
		// with an exclusive hard link: no partial or overwritten destination.
		path := args[1]
		rootAbs, err := filepath.Abs(*root)
		if err != nil {
			return err
		}
		targetAbs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		rootAbs, err = filepath.EvalSymlinks(rootAbs)
		if err != nil {
			return err
		}
		parent, err := filepath.EvalSymlinks(filepath.Dir(targetAbs))
		if err != nil {
			return err
		}
		targetAbs = filepath.Join(parent, filepath.Base(targetAbs))
		rel, err := filepath.Rel(rootAbs, targetAbs)
		if err != nil {
			return err
		}
		if rel == "." || (!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && rel != "..") {
			return fmt.Errorf("package output must be outside source tree")
		}
		f, err := os.CreateTemp(filepath.Dir(path), ".package-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		if _, err = f.Write(data); err != nil {
			f.Close()
			return err
		}
		if err = f.Sync(); err != nil {
			f.Close()
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
		if err = os.Link(f.Name(), path); err != nil {
			return err
		}
		fmt.Printf("Package: %s\nSHA-256: %x\nEntries: %d\n", path, sha256.Sum256(data), len(b.Entries))
		return nil
	case "verify":
		if err := exact(3); err != nil {
			return err
		}
		b, err := content.LoadPackage(args[1], args[2])
		if err != nil {
			return err
		}
		fmt.Printf("Verified %d entries\n", len(b.Entries))
		return nil
	default:
		return fmt.Errorf("unknown content command %q", args[0])
	}
}

package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/content/compiler"
)

// The default worker compiles one article (all of its translations) at a time.
// Durable checkpoint files are independently digest-pinned; final publication
// is exclusive and atomic. The checkpoint directory is operator-trusted.
func packContent(root, path, checkpoints string, maxNew int) error {
	return packContentWorkers(root, path, checkpoints, maxNew, 1)
}
func packContentWorkers(root, path, checkpoints string, maxNew, requested int) error {
	return packContentUnits(root, path, checkpoints, maxNew, requested, false)
}
func packContentUnits(root, path, checkpoints string, maxNew, requested int, localeUnits bool) error {
	if requested < 0 || requested > maxPackWorkers || maxNew < 0 {
		return fmt.Errorf("invalid worker or step budget")
	}
	rootAbs, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	rootAbs, err = filepath.Abs(rootAbs)
	if err != nil {
		return err
	}
	outside := func(path string) error {
		parent, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return err
		}
		parent, err = filepath.Abs(parent)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(rootAbs, filepath.Join(parent, filepath.Base(path)))
		if err != nil {
			return err
		}
		if rel == "." || rel != ".." && !startsOutside(rel) {
			return fmt.Errorf("output must be outside source tree")
		}
		return nil
	}
	if err = outside(path); err != nil {
		return err
	}
	if err = outside(checkpoints); err != nil {
		return err
	}
	if _, err = os.Lstat(path); !os.IsNotExist(err) {
		return fmt.Errorf("destination already exists or unavailable")
	}
	if err = os.MkdirAll(checkpoints, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(checkpoints)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("checkpoint directory must be private")
	}
	// Only one worker per checkpoint directory; flock releases on process death.
	lock, err := lockCheckpoints(checkpoints)
	if err != nil {
		return err
	}
	defer lock.Close()
	before, err := compiler.Fingerprint(root)
	if err != nil {
		return err
	}
	math, err := compiler.MathFingerprint()
	if err != nil {
		return err
	}
	tool, err := toolDigest()
	if err != nil {
		return err
	}
	spool, err := os.CreateTemp(filepath.Dir(path), ".packed-spool-*")
	if err != nil {
		return err
	}
	defer os.Remove(spool.Name())
	defer spool.Close()
	writer := content.NewPackWriter(spool)
	dirs, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	// Work descriptors are small; payloads remain limited to one batch.
	jobs := make([]packJob, 0, len(dirs))
	for _, d := range dirs {
		fp, err := compiler.ArticleFingerprint(root, d.Name())
		if err != nil {
			return err
		}
		locales := []string{""}
		if localeUnits {
			locales, err = compiler.ArticleLocales(root, d.Name())
			if err != nil {
				return err
			}
		}
		for _, locale := range locales {
			key := fmt.Sprintf("%x", sha256.Sum256([]byte(tool+":"+math+":"+fp+":"+locale)))
			jobs = append(jobs, packJob{id: d.Name(), locale: locale, path: filepath.Join(checkpoints, key+".json"), fingerprint: fp, math: math})
			if len(jobs) > 10000 {
				return fmt.Errorf("too many work units")
			}
		}
	}
	completed := 0
	previousWorkers := 0
	for start := 0; start < len(jobs); {
		workers := packWorkers(requested)
		if maxNew > 0 {
			workers = min(workers, maxNew-completed)
		}
		if workers != previousWorkers {
			fmt.Printf("Pack workers: %d\n", workers)
			previousWorkers = workers
		}
		end := min(start+workers, len(jobs))
		batch := jobs[start:end]
		results := compileBatch(root, batch)
		for i, result := range results {
			if result.err != nil {
				return result.err
			}
			if err = writer.Append(*result.bundle); err != nil {
				return err
			}
			job := batch[i]
			label := job.id
			if job.locale != "" {
				label += "/" + job.locale
			}
			fmt.Printf("Checkpoint %s reused=%t entries=%d\n", label, result.reused, len(result.bundle.Entries))
			if !result.reused {
				completed++
			}
		}
		if maxNew > 0 && completed >= maxNew {
			fmt.Println("Step budget reached; checkpoints saved. Resume with the same command.")
			return nil
		}
		start = end
	}

	after, err := compiler.Fingerprint(root)
	if err != nil {
		return err
	}
	mathAfter, err := compiler.MathFingerprint()
	if err != nil {
		return err
	}
	if before != after || math != mathAfter {
		return fmt.Errorf("source or tool changed during packing")
	}
	if _, err = spool.Seek(0, io.SeekStart); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".packed-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	h := sha256.New()
	if err = writer.Finish(io.MultiWriter(f, h), spool); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", h.Sum(nil))
	packed, err := content.LoadPacked(f.Name(), digest)
	if err != nil {
		return err
	}
	entries := len(packed.Bundle.Entries)
	packed.Close()
	if err = os.Link(f.Name(), path); err != nil {
		return err
	}
	fmt.Printf("Package: %s\nSHA-256: %s\nEntries: %d\n", path, digest, entries)
	return nil
}

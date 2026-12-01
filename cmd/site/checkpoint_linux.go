//go:build linux

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/content/compiler"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func startsOutside(rel string) bool { return strings.HasPrefix(rel, ".."+string(os.PathSeparator)) }
func lockCheckpoints(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("checkpoint worker already running: %w", err)
	}
	return f, nil
}

type checkpointEnvelope struct {
	Digest  string
	Payload json.RawMessage
}

func loadOrCompileCheckpoint(root, id, locale, path, expected, math string) (*content.Bundle, bool, error) {
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Size() > content.MaxPackageBytes+4096 {
			return nil, false, fmt.Errorf("invalid checkpoint")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, false, err
		}
		var c checkpointEnvelope
		if err = json.Unmarshal(data, &c); err != nil {
			return nil, false, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(c.Payload)) != c.Digest {
			return nil, false, fmt.Errorf("checkpoint digest mismatch")
		}
		var p content.Package
		if err = json.Unmarshal(c.Payload, &p); err != nil {
			return nil, false, err
		}
		if err = p.Validate(); err != nil {
			return nil, false, err
		}
		for _, e := range p.Bundle.Entries {
			if e.ID != id || locale != "" && e.Locale != locale {
				return nil, false, fmt.Errorf("checkpoint article mismatch")
			}
		}
		if locale != "" && len(p.Bundle.Entries) != 1 {
			return nil, false, fmt.Errorf("checkpoint locale count mismatch")
		}
		return &p.Bundle, true, nil
	} else if !os.IsNotExist(err) {
		return nil, false, err
	}
	before, err := compiler.ArticleFingerprint(root, id)
	if err != nil {
		return nil, false, err
	}
	if before != expected {
		return nil, false, fmt.Errorf("article changed before compilation")
	}
	var b content.Bundle
	if locale == "" {
		b, err = compiler.CompileArticle(root, id)
	} else {
		b, err = compiler.CompileLocale(root, id, locale)
	}
	if err != nil {
		return nil, false, err
	}
	after, err := compiler.ArticleFingerprint(root, id)
	if err != nil || before != after {
		return nil, false, fmt.Errorf("article changed during compile")
	}
	if locale != "" && len(b.Entries) != 1 {
		return nil, false, fmt.Errorf("locale disappeared during compile")
	}
	mathAfter, err := compiler.MathFingerprint()
	if err != nil || mathAfter != math {
		return nil, false, fmt.Errorf("math tools changed during compile")
	}
	payload, err := json.Marshal(content.NewPackage(b))
	if err != nil {
		return nil, false, err
	}
	if len(payload) > content.MaxPackageBytes {
		return nil, false, fmt.Errorf("single work-unit checkpoint exceeds cap")
	}
	data, err := json.Marshal(checkpointEnvelope{fmt.Sprintf("%x", sha256.Sum256(payload)), payload})
	if err != nil {
		return nil, false, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".checkpoint-*")
	if err != nil {
		return nil, false, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.Write(data); err != nil {
		return nil, false, err
	}
	if err = f.Sync(); err != nil {
		return nil, false, err
	}
	if err = f.Close(); err != nil {
		return nil, false, err
	}
	if err = os.Link(f.Name(), path); err != nil {
		return nil, false, err
	}
	return &b, false, nil
}

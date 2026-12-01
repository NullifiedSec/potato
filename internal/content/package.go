package content

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/site/assets"
)

// Package contract must change when article template or rendering semantics
// change incompatibly. CSS URLs are independently checked against this binary.
const PackageContract = "article-v3"
const MaxPackageBytes = 16 << 20

type Package struct {
	Contract string            `json:"contract"`
	Styles   map[string]string `json:"styles"`
	Bundle   Bundle            `json:"bundle"`
}

func NewPackage(b Bundle) Package {
	styles := map[string]string{}
	for _, name := range assets.Names() {
		styles[name] = assets.URL(name)
	}
	return Package{PackageContract, styles, b}
}

var packageSlug = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
var packageAsset = regexp.MustCompile(`^[a-f0-9]{64}/[a-zA-Z0-9][a-zA-Z0-9_.-]{0,119}\.(png|jpg|jpeg)$`)

// The digest is pinned by a trusted operator. A package is executable-trust
// content (HTML bytes); this is integrity and compatibility, not sanitization
// of arbitrary third-party packages.
func LoadPackage(path, digest string) (*Bundle, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxPackageBytes {
		return nil, fmt.Errorf("package must be a bounded regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxPackageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxPackageBytes {
		return nil, fmt.Errorf("package exceeds size limit")
	}
	sum := sha256.Sum256(data)
	if len(digest) != 64 || hex.EncodeToString(sum[:]) != digest {
		return nil, fmt.Errorf("package digest mismatch")
	}
	var p Package
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err = d.Decode(&p); err != nil {
		return nil, err
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("trailing package data")
	}
	if err = p.Validate(); err != nil {
		return nil, err
	}
	p.Bundle.PrepareSearch()
	return &p.Bundle, nil
}
func (p Package) Validate() error { return p.validate(nil) }
func (p Package) validate(payload func(int, Entry) error) error {
	if p.Contract != PackageContract || p.Bundle.Version != BundleVersion {
		return fmt.Errorf("incompatible package contract")
	}
	if len(p.Styles) != len(assets.Names()) {
		return fmt.Errorf("incompatible stylesheet set")
	}
	for _, name := range assets.Names() {
		if p.Styles[name] != assets.URL(name) {
			return fmt.Errorf("incompatible stylesheet %s", name)
		}
	}
	if len(p.Bundle.Entries) > 10000 {
		return fmt.Errorf("too many entries")
	}
	seen := map[string]bool{}
	for i, e := range p.Bundle.Entries {
		if _, ok := Locale(e.Locale); !ok || len(e.ID) > 100 || !packageSlug.MatchString(e.ID) || strings.TrimSpace(e.Title) == "" || len(e.Title) > 512 {
			return fmt.Errorf("invalid article identity")
		}
		switch e.Status {
		case Published, Scheduled, Unlisted:
		default:
			return fmt.Errorf("private or invalid article status in package")
		}
		if e.Status == Scheduled && e.Window.PublishAt == nil {
			return fmt.Errorf("scheduled entry lacks date")
		}
		if e.Window.PublishAt != nil && e.Window.ExpireAt != nil && !e.Window.PublishAt.Before(*e.Window.ExpireAt) {
			return fmt.Errorf("invalid publication window")
		}
		if seen[e.URL()] {
			return fmt.Errorf("duplicate article")
		}
		seen[e.URL()] = true
		if len(e.Variants) != 9 {
			return fmt.Errorf("missing or unexpected representations")
		}
		if payload != nil {
			if err := payload(i, e); err != nil {
				return err
			}
			continue
		}
		for _, mode := range privacy.Modes() {
			for _, profile := range delivery.Profiles() {
				v, ok := e.Variants[privacy.VariantKey(mode, string(profile))]
				if !ok || len(v.HTML) == 0 || len(v.Gzip) == 0 || len(v.Brotli) == 0 {
					return fmt.Errorf("empty representation")
				}
			}
		}
		for k, a := range e.Media {
			hash := fmt.Sprintf("%x/", sha256.Sum256(a.Data))
			if !validMedia(k, a) || !strings.HasPrefix(k, hash) || len(a.Data) == 0 || len(a.Data) > 8<<20 {
				return fmt.Errorf("invalid package media")
			}

		}
	}
	for locale, index := range p.Bundle.Index {
		if _, ok := Locale(locale); !ok {
			return fmt.Errorf("invalid index locale")
		}
		for term, ids := range index {
			if term == "" {
				return fmt.Errorf("empty index term")
			}
			prev := -1
			for _, i := range ids {
				if i <= prev || i < 0 || i >= len(p.Bundle.Entries) {
					return fmt.Errorf("invalid index posting")
				}
				e := p.Bundle.Entries[i]
				if e.Locale != locale || !e.Indexable || e.Status == Unlisted {
					return fmt.Errorf("ineligible index posting")
				}
				prev = i
			}
		}
	}
	return nil
}

func validMedia(k string, a Media) bool {
	return packageAsset.MatchString(k) && a.Width >= 1 && a.Height >= 1 && a.Width <= 4096 && a.Height <= 4096 &&
		((a.Type == "image/png" && strings.HasSuffix(k, ".png")) || (a.Type == "image/jpeg" && (strings.HasSuffix(k, ".jpg") || strings.HasSuffix(k, ".jpeg"))))
}

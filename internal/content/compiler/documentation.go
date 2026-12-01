package compiler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/a-h/templ"
	"github.com/NullifiedSec/potato/internal/buildcompress"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	documentation "github.com/NullifiedSec/potato/internal/documentation"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/site/views"
	"github.com/NullifiedSec/potato/internal/strictjson"
)

// Documentation sources are explicitly allowlisted, not discovered from
// internal engineering reports. No images or blog wikilinks in this contract.
func CompileDocumentation(root string) (documentation.Artifact, string, error) {
	var a documentation.Artifact
	raw, err := readRegular(filepath.Join(root, "navigation.json"))
	if err != nil {
		return a, "", err
	}
	if err = strictjson.Decode(raw, &a.Catalog); err != nil {
		return a, "", err
	}
	if err = a.Catalog.Validate(); err != nil {
		return a, "", err
	}
	sources := map[string][]byte{}
	allowed := map[string]bool{}
	var parts [][]byte
	total := 0
	parts = append(parts, raw)
	for _, s := range a.Catalog.Sections {
		for _, p := range s.Pages {
			source, err := readRegular(filepath.Join(root, p.ID+".md"))
			if err != nil {
				return a, "", err
			}
			if strings.TrimSpace(string(source)) == "" {
				return a, "", fmt.Errorf("empty documentation %s", p.ID)
			}
			total += len(source)
			if len(source) > 64<<10 || total > 512<<10 {
				return a, "", fmt.Errorf("documentation source budget exceeded")
			}
			sources[p.ID] = source
			allowed[p.ID] = true
			parts = append(parts, source)
		}
	}
	fingerprint := docDigest(parts)
	b := content.Bundle{Version: content.BundleVersion, Index: map[string]map[string][]int{"en": {}}}
	for _, s := range a.Catalog.Sections {
		for _, p := range s.Pages {
			e := content.Entry{ID: p.ID, Locale: "en", Title: p.Title, Status: content.Published, Indexable: true, Variants: map[string]content.Variant{}}
			var terms []string
			for _, mode := range privacy.Modes() {
				graphical, found, err := markdownMode(sources[p.ID], "rich", nil, false, mode, allowed)
				if err != nil {
					return a, "", fmt.Errorf("docs %s: %w", p.ID, err)
				}
				if mode == privacy.Standard {
					terms = found
				}
				terminal, _, err := markdownMode(sources[p.ID], "rich", nil, true, mode, allowed)
				if err != nil {
					return a, "", err
				}
				for _, profile := range delivery.Profiles() {
					fragment := graphical
					if profile == delivery.Terminal {
						fragment = terminal
					}
					var rendered bytes.Buffer
					if err := views.DocumentationPage(profile, a.Catalog, p, templ.Raw(string(fragment))).Render(privacy.WithMode(context.Background(), mode), &rendered); err != nil {
						return a, "", err
					}
					gz, br, err := buildcompress.Encode(rendered.Bytes())
					if err != nil {
						return a, "", err
					}
					e.Variants[privacy.VariantKey(mode, string(profile))] = content.Variant{HTML: rendered.Bytes(), Gzip: gz, Brotli: br}
				}
			}
			seen := map[string]bool{}
			for _, term := range append(terms, content.Tokens(p.Title)...) {
				if !seen[term] {
					b.Index["en"][term] = append(b.Index["en"][term], len(b.Entries))
					seen[term] = true
				}
			}
			b.Entries = append(b.Entries, e)
		}
	}
	a.Package = content.NewPackage(b)
	return a, fingerprint, a.Validate()
}

func DocumentationFingerprint(root string) (string, error) {
	raw, err := readRegular(filepath.Join(root, "navigation.json"))
	if err != nil {
		return "", err
	}
	var c documentation.Catalog
	if err = strictjson.Decode(raw, &c); err != nil {
		return "", err
	}
	if err = c.Validate(); err != nil {
		return "", err
	}
	parts := [][]byte{raw}
	total := 0
	for _, s := range c.Sections {
		for _, p := range s.Pages {
			source, err := readRegular(filepath.Join(root, p.ID+".md"))
			if err != nil {
				return "", err
			}
			total += len(source)
			if len(source) > 64<<10 || total > 512<<10 {
				return "", fmt.Errorf("documentation source budget exceeded")
			}
			parts = append(parts, source)
		}
	}
	return docDigest(parts), nil
}

func docDigest(parts [][]byte) string {
	h := sha256.New()
	for _, p := range parts {
		hashField(h, p)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

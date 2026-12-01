// Package compiler turns trusted repository sources into one immutable content
// bundle. It is imported only by the developer command, not the HTTP server.
package compiler

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"net/url"
	"github.com/NullifiedSec/potato/internal/buildcompress"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/site/views"
	"github.com/NullifiedSec/potato/internal/strictjson"
)

const maxSourceBytes = 1 << 20

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

type LocaleSource struct {
	Status      content.Status `json:"status,omitempty"`
	Source      string         `json:"source"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	PublishAt   *time.Time     `json:"publishAt,omitempty"`
	ExpireAt    *time.Time     `json:"expireAt,omitempty"`
}
type Metadata struct {
	ResponsiveImages bool                    `json:"responsiveImages,omitempty"`
	ID               string                  `json:"id"`
	Author           string                  `json:"author,omitempty"`
	Status           content.Status          `json:"status"`
	Publication      content.Window          `json:"publication"`
	Locales          map[string]LocaleSource `json:"locales"`
	Tags             []string                `json:"tags,omitempty"`
	Render           string                  `json:"render,omitempty"`
	Dialect          string                  `json:"dialect,omitempty"`
	Indexable        *bool                   `json:"indexable,omitempty"`
}

// Compile reads direct child directories only. Draft/preview/archive/expired
// metadata is validated, but their Markdown is never read or compiled.
func Compile(root string) (content.Bundle, error) { return compile(root, "", "") }
func CompileArticle(root, id string) (content.Bundle, error) {
	if len(id) > 100 || !slugPattern.MatchString(id) {
		return content.Bundle{}, fmt.Errorf("invalid article slug")
	}
	return compile(root, id, "")
}

// CompileLocale preserves the full compiler's rendering contract, but retains
// only a single translation. Article metadata and publication are still validated.
func CompileLocale(root, id, locale string) (content.Bundle, error) {
	if len(id) > 100 || !slugPattern.MatchString(id) {
		return content.Bundle{}, fmt.Errorf("invalid article slug")
	}
	if _, ok := content.Locale(locale); !ok {
		return content.Bundle{}, fmt.Errorf("unsupported locale")
	}
	return compile(root, id, locale)
}

// ArticleLocales returns canonical work units, excluding private bodies.
func ArticleLocales(root, id string) ([]string, error) {
	if len(id) > 100 || !slugPattern.MatchString(id) {
		return nil, fmt.Errorf("invalid article slug")
	}
	base := filepath.Join(root, id)
	info, err := os.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("expected article directory")
	}
	m, err := readMetadata(filepath.Join(base, "metadata.json"), id)
	if err != nil {
		return nil, err
	}
	switch m.Status {
	case content.Draft, content.Preview, content.Archived, content.Expired:
		return nil, nil
	}
	locales := make([]string, 0, len(m.Locales))
	for l, source := range m.Locales {
		if localeHeld(source) {
			continue
		}
		locales = append(locales, l)
	}
	sort.Strings(locales)
	return locales, nil
}
func compile(root, only, onlyLocale string) (content.Bundle, error) {
	bundle := content.Bundle{Version: content.BundleVersion, Index: make(map[string]map[string][]int)}
	dirs, err := os.ReadDir(root)
	if err != nil {
		return bundle, err
	}
	found := only == ""
	for _, dir := range dirs {
		if only != "" && dir.Name() != only {
			continue
		}
		found = true
		if !dir.IsDir() {
			return bundle, fmt.Errorf("unexpected content entry %q (expected directory)", dir.Name())
		}
		base := filepath.Join(root, dir.Name())
		meta, err := readMetadata(filepath.Join(base, "metadata.json"), dir.Name())
		if err != nil {
			return bundle, fmt.Errorf("%s: %w", dir.Name(), err)
		}
		switch meta.Status {
		case content.Draft, content.Preview, content.Archived, content.Expired:
			continue
		}
		if onlyLocale != "" {
			if _, ok := meta.Locales[onlyLocale]; !ok {
				return bundle, fmt.Errorf("translation not found")
			}
		}
		locales := make([]string, 0, len(meta.Locales))
		for locale := range meta.Locales {
			locales = append(locales, locale)
		}
		sort.Strings(locales)
		for _, locale := range locales {
			if onlyLocale != "" && locale != onlyLocale {
				continue
			}
			l := meta.Locales[locale]
			if localeHeld(l) {
				continue
			}
			source, err := readRegular(filepath.Join(base, l.Source))
			if err != nil {
				return bundle, fmt.Errorf("%s/%s: %w", meta.ID, locale, err)
			}
			if strings.TrimSpace(string(source)) == "" {
				return bundle, fmt.Errorf("%s/%s: empty public source", meta.ID, locale)
			}
			media := &mediaResolver{responsive: meta.ResponsiveImages, base: base, locale: locale, id: meta.ID, assets: make(map[string]content.Media), byName: make(map[string]string)}
			entry := content.Entry{ID: meta.ID, Locale: locale, Title: l.Title, Description: l.Description, Author: meta.Author, Status: meta.Status,
				Window: effectiveWindow(meta.Publication, l), Indexable: meta.Indexable == nil || *meta.Indexable, Variants: make(map[string]content.Variant), Media: media.assets}
			var terms []string
			for _, mode := range privacy.Modes() {
				html, found, err := markdownMode(source, meta.Dialect, media, false, mode)
				if err != nil {
					return bundle, fmt.Errorf("%s/%s: %w", meta.ID, locale, err)
				}
				if mode == privacy.Standard {
					terms = found
				}
				terminalHTML, _, err := markdownMode(source, meta.Dialect, media, true, mode)
				if err != nil {
					return bundle, err
				}
				for _, p := range delivery.Profiles() {
					fragment := html
					if p == delivery.Terminal {
						fragment = terminalHTML
					}
					labels, _ := content.Locale(locale)
					var b bytes.Buffer
					// Only compiler-rendered trusted Markdown enters templ.Raw.
					view := views.Article(p, locale, labels, entry.Title, entry.Author, templ.Raw(string(fragment)))
					if err := view.Render(views.ArticleContext(privacy.WithMode(context.Background(), mode), entry), &b); err != nil {
						return bundle, err
					}
					gz, br, err := buildcompress.Encode(b.Bytes())
					if err != nil {
						return bundle, err
					}
					entry.Variants[privacy.VariantKey(mode, string(p))] = content.Variant{HTML: b.Bytes(), Gzip: gz, Brotli: br}
				}
			}
			i := len(bundle.Entries)
			bundle.Entries = append(bundle.Entries, entry)
			if entry.Indexable && entry.Status != content.Unlisted {
				if bundle.Index[locale] == nil {
					bundle.Index[locale] = make(map[string][]int)
				}
				seen := map[string]bool{}
				for _, term := range append(terms, content.TokensFor(locale, entry.Title+" "+strings.Join(meta.Tags, " "))...) {
					if !seen[term] {
						seen[term] = true
						bundle.Index[locale][term] = append(bundle.Index[locale][term], i)
					}
				}
			}
		}
	}
	if !found {
		return bundle, fmt.Errorf("article not found")
	}
	return bundle, nil
}

func readRegular(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular file: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSourceBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSourceBytes {
		return nil, fmt.Errorf("source exceeds %d bytes", maxSourceBytes)
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("invalid UTF-8")
	}
	return data, nil
}

func readMetadata(path, dir string) (Metadata, error) {
	var m Metadata
	data, err := readRegular(path)
	if err != nil {
		return m, err
	}
	if err := strictjson.Decode(data, &m); err != nil {
		return m, err
	}
	if m.ID != dir || len(m.ID) > 100 || !slugPattern.MatchString(m.ID) {
		return m, fmt.Errorf("id must match a lowercase slug directory")
	}
	switch m.Status {
	case content.Draft, content.Preview, content.Scheduled, content.Published, content.Unlisted, content.Archived, content.Expired:
	default:
		return m, fmt.Errorf("unsupported status %q", m.Status)
	}
	if m.Status == content.Scheduled && m.Publication.PublishAt == nil {
		return m, fmt.Errorf("scheduled content requires publication.publishAt")
	}
	if m.Render != "" && m.Render != "ssg" {
		return m, fmt.Errorf("content rendering mode not supported yet: %q", m.Render)
	}
	switch m.Dialect {
	case "", "extended", "gfm", "commonmark", "rich", "extra", "academic", "mdx":
	default:
		return m, fmt.Errorf("unsupported Markdown dialect %q", m.Dialect)
	}
	if len(m.Locales) == 0 {
		return m, fmt.Errorf("at least one locale required")
	}
	if err := validateWindow(m.Publication); err != nil {
		return m, err
	}
	for locale, l := range m.Locales {
		if l.Status != "" && l.Status != content.Draft && l.Status != content.Preview {
			return m, fmt.Errorf("locale %s status must be draft, preview or omitted (inherit)", locale)
		}
		if _, ok := content.Locale(locale); !ok {
			return m, fmt.Errorf("unsupported locale %q", locale)
		}
		if l.Source != sourceName(locale, m.Dialect) {
			return m, fmt.Errorf("locale %s source must be %s", locale, sourceName(locale, m.Dialect))
		}
		if strings.TrimSpace(l.Title) == "" || len(l.Title) > 512 {
			return m, fmt.Errorf("locale %s requires title of at most 512 bytes", locale)
		}
		if len(l.Description) > 1024 || strings.ContainsAny(l.Description, "\r\n") {
			return m, fmt.Errorf("locale %s description must be a single line of at most 1024 bytes", locale)
		}
		if err := validateWindow(effectiveWindow(m.Publication, l)); err != nil {
			return m, fmt.Errorf("locale %s: %w", locale, err)
		}
	}
	return m, nil
}

// Translation holds may only narrow global publication. They never grant
// visibility or alter the serialized public bundle contract.
func localeHeld(l LocaleSource) bool { return l.Status == content.Draft || l.Status == content.Preview }

// Locale windows may narrow, never widen, the global publication window.
func effectiveWindow(global content.Window, l LocaleSource) content.Window {
	w := global
	if l.PublishAt != nil && (w.PublishAt == nil || l.PublishAt.After(*w.PublishAt)) {
		w.PublishAt = l.PublishAt
	}
	if l.ExpireAt != nil && (w.ExpireAt == nil || l.ExpireAt.Before(*w.ExpireAt)) {
		w.ExpireAt = l.ExpireAt
	}
	return w
}
func validateWindow(w content.Window) error {
	if w.PublishAt != nil && w.ExpireAt != nil && !w.PublishAt.Before(*w.ExpireAt) {
		return fmt.Errorf("publishAt must precede expireAt")
	}
	return nil
}

func sourceName(locale, dialect string) string {
	if dialect == "mdx" {
		return locale + ".mdx"
	}
	return locale + ".md"
}
func markdown(source []byte, dialect string) ([]byte, []string, error) {
	return markdownProfile(source, dialect, nil, false)
}

func markdownProfile(source []byte, dialect string, media *mediaResolver, terminal bool) ([]byte, []string, error) {
	return markdownMode(source, dialect, media, terminal, privacy.Standard)
}

func markdownMode(source []byte, dialect string, media *mediaResolver, terminal bool, mode privacy.Mode, docLinks ...map[string]bool) ([]byte, []string, error) {
	r := &richRenderer{media: media, terminal: terminal, mode: mode, advancedEnabled: dialect == "rich" || dialect == "academic" || dialect == "mdx", mdxEnabled: dialect == "mdx"}
	opts := []goldmark.Option{goldmark.WithParserOptions(parser.WithAutoHeadingID()), goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(r, 100)))}
	switch dialect {
	case "gfm":
		opts = append(opts, goldmark.WithExtensions(extension.GFM))
	case "extra", "academic":
		opts = append(opts, goldmark.WithExtensions(extension.Table, extension.Footnote, extension.DefinitionList))
	case "", "extended", "rich", "mdx":
		opts = append(opts, goldmark.WithExtensions(extension.GFM, extension.Footnote, extension.DefinitionList, extension.Typographer))
	}
	if r.advancedEnabled {
		opts = append(opts, goldmark.WithParserOptions(parser.WithInlineParsers(util.Prioritized(mathParser{}, 100), util.Prioritized(referenceParser{}, 50))))
	}
	if r.mdxEnabled {
		opts = append(opts, goldmark.WithParserOptions(parser.WithBlockParsers(util.Prioritized(mdxParser{}, 850))))
	}
	md := goldmark.New(opts...)
	doc := md.Parser().Parse(text.NewReader(source))
	if r.mdxEnabled {
		if err := validateMDX(doc, source); err != nil {
			return nil, nil, err
		}
	}
	locale := "en"
	if media != nil {
		locale = media.locale
	}
	var terms []string
	err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch t := n.(type) {
		case *ast.FencedCodeBlock:
			if r.advancedEnabled {
				switch string(t.Language(source)) {
				case "potato-references":
					if r.references != nil {
						return ast.WalkStop, fmt.Errorf("duplicate bibliography")
					}
					rows, err := parseReferences(fenceSource(t, source))
					if err != nil {
						return ast.WalkStop, err
					}
					r.references = make(map[string]int, len(rows))
					for i, v := range rows {
						r.references[v.ID] = i
						terms = append(terms, content.TokensFor(locale, v.Title+" "+v.Author)...)
					}
				case "dot", "graphviz":
					g, err := parseDOT(fenceSource(t, source))
					if err != nil {
						return ast.WalkStop, err
					}
					terms = append(terms, content.TokensFor(locale, graphTerms(g))...)
				case "plantuml":
					s, err := parseSequence(fenceSource(t, source))
					if err != nil {
						return ast.WalkStop, err
					}
					terms = append(terms, content.TokensFor(locale, s.terms())...)
				case "potato-graph", "mermaid":
					g, err := parseGraph(string(t.Language(source)), fenceSource(t, source))
					if err != nil {
						return ast.WalkStop, err
					}
					terms = append(terms, content.TokensFor(locale, graphTerms(g))...)
				default:
					if decode := components[string(t.Language(source))]; decode != nil {
						c, err := decode(fenceSource(t, source))
						if err != nil {
							return ast.WalkStop, err
						}
						terms = append(terms, content.TokensFor(locale, c.text)...)
					}
				}
			}
		case *ast.Heading:
			if r.advancedEnabled {
				if raw, ok := t.AttributeString("id"); ok {
					if id, ok := raw.([]byte); ok {
						r.headings = append(r.headings, heading{string(id), string(t.Text(source)), t.Level})
					}
				}
			}
		case *ast.AutoLink:
			if len(docLinks) > 0 {
				return ast.WalkStop, fmt.Errorf("documentation autolinks are unsupported; use sibling links")
			}
		case *ast.Link:
			if len(docLinks) > 0 {
				u, err := url.Parse(string(t.Destination))
				if err != nil || u.IsAbs() || u.Host != "" || u.RawQuery != "" || u.ForceQuery || u.RawPath != "" {
					return ast.WalkStop, fmt.Errorf("documentation links must be sibling page IDs or local anchors")
				}
				if u.Path != "" {
					if !docLinks[0][u.Path] {
						return ast.WalkStop, fmt.Errorf("unknown documentation link %q", u.Path)
					}
					u.Path = privacy.Path(mode, "/docs/"+u.Path)
					t.Destination = []byte(u.String())
				}
			}
			if mode != privacy.Standard && media != nil {
				// Preserve anchors, external links and explicit user navigation;
				// scope relative application links to the active privacy mode.
				u, err := url.Parse(string(t.Destination))
				if err == nil && !u.IsAbs() && u.Host == "" && u.Path != "" && !strings.HasPrefix(string(t.Destination), "//") {
					base := &url.URL{Path: "/" + media.locale + "/blog/" + media.id}
					resolved := base.ResolveReference(u)
					if strings.HasPrefix(resolved.Path, "/") && !strings.HasPrefix(resolved.Path, "//") {
						targetMode, local := privacy.Split(resolved.Path)
						// Explicit strict links must not be weakened by private mode.
						target := mode
						if targetMode == privacy.Strict {
							target = privacy.Strict
						}
						resolved.Path = privacy.Path(target, local)
						resolved.RawPath = ""
						t.Destination = []byte(resolved.String())
					}
				}
			}
		case *mdxBlock:
			if t.err != nil {
				return ast.WalkStop, t.err
			}
			terms = append(terms, content.TokensFor(locale, t.value.text)...)
		case *authorRef:
			if len(docLinks) > 0 && !t.cite {
				return ast.WalkStop, fmt.Errorf("documentation uses explicit sibling links, not blog wikilinks")
			}
			if !t.cite {
				terms = append(terms, content.TokensFor(locale, t.label)...)
			}
		case *ast.Text:
			terms = append(terms, content.TokensFor(locale, string(t.Segment.Value(source)))...)
		case *ast.String:
			terms = append(terms, content.TokensFor(locale, string(t.Value))...)
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return nil, nil, err
	}
	for _, h := range r.headings {
		if strings.HasPrefix(h.id, "potato-ref-") && r.references != nil {
			return nil, nil, fmt.Errorf("heading collides with bibliography namespace")
		}
	}
	var b bytes.Buffer
	// Default renderer intentionally omits raw HTML and dangerous link URLs.
	if err := md.Renderer().Render(&b, source, doc); err != nil {
		return nil, nil, err
	}
	return b.Bytes(), terms, nil
}

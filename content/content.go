package content

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxSourceBytes = 1 << 20
	maxDocuments   = 10000
	maxSlugBytes   = 100
	maxTitleBytes  = 512
	maxSummary     = 1024
	wordsPerMinute = 200
)

var (
	slugPattern   = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	localePattern = regexp.MustCompile(`^[a-z]{2}(?:-[a-z0-9]{2,8})?$`)
)

// Option configures LoadFS.
type Option func(*config)

type config struct {
	includeDrafts bool
}

// IncludeDrafts keeps documents marked draft in the collection.
// List, BySlug, ByLocaleSlug, ByLocale, ByTag, and Len still omit drafts
// unless this option is set.
func IncludeDrafts() Option {
	return func(c *config) { c.includeDrafts = true }
}

// Document is one compiled Markdown file. HTML is compiler-produced and
// safe to interpolate as trusted markup. Tags is a defensive copy.
type Document struct {
	Slug        string
	Title       string
	Summary     string
	Description string
	Date        time.Time
	Tags        []string
	Locale      string
	Draft       bool
	Author      string
	WordCount   int
	ReadingTime time.Duration
	HTML        template.HTML
	Hash        string
	ETag        string
}

// Collection is an immutable set of compiled documents.
type Collection struct {
	docs          []Document
	bySlug        map[string][]int
	byLocaleSlug  map[string]int
	includeDrafts bool
}

// LoadFS compiles Markdown files with frontmatter from fsys.
func LoadFS(fsys fs.FS, opts ...Option) (*Collection, error) {
	return CompileFS(fsys, opts...)
}

// CompileFS is an alias for LoadFS.
func CompileFS(fsys fs.FS, opts ...Option) (*Collection, error) {
	if fsys == nil {
		return nil, fmt.Errorf("content: nil filesystem")
	}
	cfg := config{}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	paths, err := markdownPaths(fsys)
	if err != nil {
		return nil, err
	}
	if len(paths) > maxDocuments {
		return nil, fmt.Errorf("content: too many markdown files")
	}

	type pending struct {
		path string
		doc  Document
		body []byte
		raw  []byte
	}
	seen := make(map[string]string, len(paths))
	items := make([]pending, 0, len(paths))
	for _, p := range paths {
		raw, err := readSource(fsys, p)
		if err != nil {
			return nil, err
		}
		doc, body, err := parseDocument(p, raw)
		if err != nil {
			return nil, err
		}
		key := localeSlugKey(doc.Locale, doc.Slug)
		if prev, ok := seen[key]; ok {
			return nil, fmt.Errorf("content: duplicate slug %q in locale %q (%s and %s)", doc.Slug, doc.Locale, prev, p)
		}
		seen[key] = p
		items = append(items, pending{path: p, doc: doc, body: body, raw: raw})
	}

	var staged []stagedDoc
	compileIDs := make([]string, len(items))
	for i, item := range items {
		if item.doc.Draft && !cfg.includeDrafts {
			continue
		}
		if strings.TrimSpace(string(item.body)) == "" {
			return nil, fmt.Errorf("content: %s: empty markdown body", item.path)
		}
		id := fmt.Sprintf("doc-%d", i)
		compileIDs[i] = id
		staged = append(staged, stagedDoc{
			id:          id,
			slug:        item.doc.Slug,
			title:       item.doc.Title,
			description: item.doc.Description,
			author:      item.doc.Author,
			body:        item.body,
		})
	}
	rendered, err := compileDocuments(staged)
	if err != nil {
		return nil, err
	}

	docs := make([]Document, 0, len(items))
	for i, item := range items {
		if item.doc.Draft && !cfg.includeDrafts {
			continue
		}
		html, ok := rendered[compileIDs[i]]
		if !ok {
			return nil, fmt.Errorf("content: %s: compiled HTML missing", item.path)
		}
		item.doc.HTML = html
		sum := sha256.Sum256(item.raw)
		item.doc.Hash = hex.EncodeToString(sum[:])
		item.doc.ETag = `"` + item.doc.Hash + `"`
		item.doc.WordCount = wordCount(item.body)
		item.doc.ReadingTime = readingTime(item.doc.WordCount)
		item.doc.Tags = cloneStrings(item.doc.Tags)
		docs = append(docs, item.doc)
	}
	sortDocuments(docs)
	bySlug := make(map[string][]int, len(docs))
	byLocaleSlug := make(map[string]int, len(docs))
	for i, doc := range docs {
		bySlug[doc.Slug] = append(bySlug[doc.Slug], i)
		byLocaleSlug[localeSlugKey(doc.Locale, doc.Slug)] = i
	}
	return &Collection{docs: docs, bySlug: bySlug, byLocaleSlug: byLocaleSlug, includeDrafts: cfg.includeDrafts}, nil
}

// Len returns the number of documents visible in this collection.
func (c *Collection) Len() int {
	if c == nil {
		return 0
	}
	return len(c.docs)
}

// List returns visible documents newest-first. Equal dates break ties by
// slug ascending, then locale ascending. The returned slice and each Tags
// field are copies.
func (c *Collection) List() []Document {
	if c == nil {
		return nil
	}
	return cloneDocuments(c.docs)
}

// BySlug returns a visible document by slug.
//
// If exactly one visible document uses slug, BySlug returns that document.
// If several locales share slug, BySlug prefers locale "en" when present;
// otherwise it returns the document whose locale is lexicographically first.
// Use ByLocaleSlug for an exact locale match.
func (c *Collection) BySlug(slug string) (Document, bool) {
	if c == nil {
		return Document{}, false
	}
	matches := c.bySlug[slug]
	if len(matches) == 0 {
		return Document{}, false
	}
	chosen := matches[0]
	if len(matches) > 1 {
		for _, i := range matches {
			if c.docs[i].Locale == "en" {
				chosen = i
				break
			}
			if c.docs[i].Locale < c.docs[chosen].Locale {
				chosen = i
			}
		}
	}
	return cloneDocument(c.docs[chosen]), true
}

// ByLocaleSlug returns a visible document for the given locale and slug.
func (c *Collection) ByLocaleSlug(locale, slug string) (Document, bool) {
	if c == nil {
		return Document{}, false
	}
	i, ok := c.byLocaleSlug[localeSlugKey(locale, slug)]
	if !ok {
		return Document{}, false
	}
	return cloneDocument(c.docs[i]), true
}

// ByLocale returns visible documents for locale, newest-first.
func (c *Collection) ByLocale(locale string) []Document {
	if c == nil {
		return nil
	}
	var out []Document
	for _, doc := range c.docs {
		if doc.Locale == locale {
			out = append(out, cloneDocument(doc))
		}
	}
	return out
}

// ByTag returns visible documents tagged with tag, newest-first.
func (c *Collection) ByTag(tag string) []Document {
	if c == nil {
		return nil
	}
	var out []Document
	for _, doc := range c.docs {
		for _, have := range doc.Tags {
			if have == tag {
				out = append(out, cloneDocument(doc))
				break
			}
		}
	}
	return out
}

func markdownPaths(fsys fs.FS) ([]string, error) {
	var paths []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("content: %s: %w", p, err)
		}
		if p == "." {
			return nil
		}
		if err := validRelPath(p); err != nil {
			return err
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("content: %s: symbolic links are not allowed", p)
		}
		if !d.Type().IsRegular() && d.Type() != 0 {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(name), ".md") {
			return nil
		}
		if strings.EqualFold(name, "README.md") {
			return nil
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	return paths, nil
}

func validRelPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") {
		return fmt.Errorf("content: invalid path")
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("content: path traversal rejected")
		}
		for _, r := range part {
			if r < 0x20 || r == 0x7f {
				return fmt.Errorf("content: path contains control characters")
			}
		}
	}
	return nil
}

func readSource(fsys fs.FS, p string) ([]byte, error) {
	f, err := fsys.Open(p)
	if err != nil {
		return nil, fmt.Errorf("content: %s: %w", p, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("content: %s: %w", p, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("content: %s: expected regular file", p)
	}
	if info.Size() > maxSourceBytes {
		return nil, fmt.Errorf("content: %s: source exceeds %d bytes", p, maxSourceBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSourceBytes+1))
	if err != nil {
		return nil, fmt.Errorf("content: %s: %w", p, err)
	}
	if len(data) > maxSourceBytes {
		return nil, fmt.Errorf("content: %s: source exceeds %d bytes", p, maxSourceBytes)
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("content: %s: invalid UTF-8", p)
	}
	return data, nil
}

func parseDocument(p string, raw []byte) (Document, []byte, error) {
	meta, body, err := splitFrontmatter(raw)
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	doc := Document{Locale: "en"}
	slug, hasSlug, err := metaString(meta, "slug")
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	if !hasSlug || strings.TrimSpace(slug) == "" {
		slug = deriveSlug(p)
	}
	if err := validateSlug(slug); err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	doc.Slug = slug

	title, ok, err := metaString(meta, "title")
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	title = strings.TrimSpace(title)
	if !ok || title == "" {
		return Document{}, nil, fmt.Errorf("content: %s: malformed frontmatter: title is required", p)
	}
	if err := validateText("title", title, maxTitleBytes, true); err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	doc.Title = title

	summary, _, err := metaString(meta, "summary")
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	description, _, err := metaString(meta, "description")
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	summary = strings.TrimSpace(summary)
	description = strings.TrimSpace(description)
	if summary == "" {
		summary = description
	}
	if description == "" {
		description = summary
	}
	if err := validateText("summary", summary, maxSummary, true); err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	if err := validateText("description", description, maxSummary, true); err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	doc.Summary = summary
	doc.Description = description

	author, _, err := metaString(meta, "author")
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	author = strings.TrimSpace(author)
	if err := validateText("author", author, maxTitleBytes, true); err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	doc.Author = author

	locale, hasLocale, err := metaString(meta, "locale")
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	if hasLocale && strings.TrimSpace(locale) != "" {
		locale = strings.TrimSpace(locale)
		if !localePattern.MatchString(locale) {
			return Document{}, nil, fmt.Errorf("content: %s: invalid locale", p)
		}
		doc.Locale = locale
	}

	dateRaw, hasDate, err := metaString(meta, "date", "published", "publishedAt", "publishAt")
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	if hasDate && strings.TrimSpace(dateRaw) != "" {
		parsed, err := parseDate(strings.TrimSpace(dateRaw))
		if err != nil {
			return Document{}, nil, fmt.Errorf("content: %s: malformed frontmatter: invalid date", p)
		}
		doc.Date = parsed
	}

	tags, err := metaStrings(meta, "tags")
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	doc.Tags, err = normalizeTags(tags)
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}

	draft, hasDraft, err := metaBool(meta, "draft")
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	if hasDraft {
		doc.Draft = draft
	}
	status, hasStatus, err := metaString(meta, "status")
	if err != nil {
		return Document{}, nil, fmt.Errorf("content: %s: %w", p, err)
	}
	if hasStatus {
		switch strings.ToLower(strings.TrimSpace(status)) {
		case "draft", "preview":
			doc.Draft = true
		case "", "published", "unlisted", "scheduled":
		default:
			return Document{}, nil, fmt.Errorf("content: %s: malformed frontmatter: unsupported status", p)
		}
	}
	return doc, body, nil
}

func deriveSlug(p string) string {
	base := path.Base(p)
	name := strings.TrimSuffix(base, path.Ext(base))
	if strings.EqualFold(name, "index") {
		dir := path.Base(path.Dir(p))
		if dir != "." && dir != "/" {
			return dir
		}
	}
	return name
}

func validateSlug(slug string) error {
	if slug == "" || len(slug) > maxSlugBytes || !slugPattern.MatchString(slug) {
		return fmt.Errorf("invalid slug")
	}
	if strings.Contains(slug, "..") || strings.ContainsAny(slug, `/\`) {
		return fmt.Errorf("invalid slug")
	}
	for _, r := range slug {
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			return fmt.Errorf("invalid slug")
		}
	}
	return nil
}

func parseDate(value string) (time.Time, error) {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date")
}

func normalizeTags(tags []string) ([]string, error) {
	if len(tags) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			return nil, fmt.Errorf("malformed frontmatter: empty tag")
		}
		if err := validateText("tag", tag, 64, true); err != nil {
			return nil, err
		}
		if seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	return out, nil
}

func wordCount(body []byte) int {
	return len(strings.Fields(string(body)))
}

func readingTime(words int) time.Duration {
	if words <= 0 {
		return 0
	}
	minutes := (words + wordsPerMinute - 1) / wordsPerMinute
	return time.Duration(minutes) * time.Minute
}

func sortDocuments(docs []Document) {
	sort.SliceStable(docs, func(i, j int) bool {
		if !docs[i].Date.Equal(docs[j].Date) {
			if docs[i].Date.IsZero() {
				return false
			}
			if docs[j].Date.IsZero() {
				return true
			}
			return docs[i].Date.After(docs[j].Date)
		}
		if docs[i].Slug != docs[j].Slug {
			return docs[i].Slug < docs[j].Slug
		}
		return docs[i].Locale < docs[j].Locale
	})
}

func localeSlugKey(locale, slug string) string {
	return locale + "\x00" + slug
}

func cloneStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneDocument(doc Document) Document {
	doc.Tags = cloneStrings(doc.Tags)
	return doc
}

func cloneDocuments(in []Document) []Document {
	out := make([]Document, len(in))
	for i, doc := range in {
		out[i] = cloneDocument(doc)
	}
	return out
}

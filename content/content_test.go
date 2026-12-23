package content

import (
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestSplitFrontmatterAndParse(t *testing.T) {
	meta, body, err := splitFrontmatter([]byte("---\ntitle: Hello\ntags:\n  - go\n  - potato\ndraft: false\n---\nBody text\n"))
	if err != nil {
		t.Fatal(err)
	}
	if meta["title"] != "Hello" {
		t.Fatalf("title: %#v", meta["title"])
	}
	tags, err := metaStrings(meta, "tags")
	if err != nil || strings.Join(tags, ",") != "go,potato" {
		t.Fatalf("tags: %v %v", tags, err)
	}
	if strings.TrimSpace(string(body)) != "Body text" {
		t.Fatalf("body: %q", body)
	}
}

func TestMalformedFrontmatter(t *testing.T) {
	cases := []string{
		"title: no fence\n\nbody",
		"---\ntitle: Missing close\n\nbody",
		"---\ntitle: One\ntitle: Two\n---\nbody",
		"---\n---\nbody",
		"---\ntitle: [unterminated\n---\nbody",
	}
	for _, src := range cases {
		_, _, err := splitFrontmatter([]byte(src))
		if err == nil {
			t.Fatalf("expected error for %q", src)
		}
	}
}

func TestLoadFSSortDraftsAndCopies(t *testing.T) {
	fsys := fstest.MapFS{
		"older.md": {Data: []byte("---\ntitle: Older\ndate: 2026-01-01\ntags: [go]\n---\nOlder body words here.\n")},
		"newer.md": {Data: []byte("---\ntitle: Newer\ndate: 2026-06-01\nsummary: Newest post\nlocale: en\n---\nNewer body.\n")},
		"tie-b.md": {Data: []byte("---\ntitle: Tie B\ndate: 2026-06-01\n---\nTie B body.\n")},
		"draft.md": {Data: []byte("---\ntitle: Secret Draft\ndate: 2026-12-01\ndraft: true\n---\nDraft body must stay hidden.\n")},
	}
	col, err := LoadFS(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if col.Len() != 3 {
		t.Fatalf("len=%d", col.Len())
	}
	list := col.List()
	got := []string{list[0].Slug, list[1].Slug, list[2].Slug}
	want := []string{"newer", "tie-b", "older"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("order %v", got)
	}
	if _, ok := col.BySlug("draft"); ok {
		t.Fatal("draft leaked")
	}
	list[0].Tags = append(list[0].Tags, "mutated")
	if tags := col.List()[0].Tags; len(tags) != 0 {
		t.Fatalf("collection tags mutated: %v", tags)
	}
	doc, ok := col.BySlug("older")
	if !ok {
		t.Fatal("missing older")
	}
	doc.Tags[0] = "mutated"
	again, _ := col.BySlug("older")
	if again.Tags[0] != "go" {
		t.Fatalf("tag copy failed: %v", again.Tags)
	}
	if again.HTML == "" || !strings.Contains(string(again.HTML), "Older body") {
		t.Fatalf("html: %s", again.HTML)
	}
	if again.WordCount == 0 || again.ReadingTime < time.Minute {
		t.Fatalf("reading stats: %d %s", again.WordCount, again.ReadingTime)
	}
	if again.Hash == "" || again.ETag != `"`+again.Hash+`"` {
		t.Fatalf("etag %q hash %q", again.ETag, again.Hash)
	}

	withDrafts, err := LoadFS(fsys, IncludeDrafts())
	if err != nil {
		t.Fatal(err)
	}
	if withDrafts.Len() != 4 {
		t.Fatalf("drafts len=%d", withDrafts.Len())
	}
	if withDrafts.List()[0].Slug != "draft" {
		t.Fatalf("newest draft: %s", withDrafts.List()[0].Slug)
	}
}

func TestDuplicateAndInvalidSlug(t *testing.T) {
	_, err := LoadFS(fstest.MapFS{
		"a.md": {Data: []byte("---\ntitle: A\nslug: same\n---\nBody A.\n")},
		"b.md": {Data: []byte("---\ntitle: B\nslug: same\n---\nBody B.\n")},
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate slug") {
		t.Fatalf("duplicate: %v", err)
	}
	_, err = LoadFS(fstest.MapFS{
		"ok.md": {Data: []byte("---\ntitle: Bad\nslug: ../etc/passwd\n---\nBody.\n")},
	})
	if err == nil || !strings.Contains(err.Error(), "invalid slug") {
		t.Fatalf("traversal slug: %v", err)
	}
	_, err = LoadFS(fstest.MapFS{
		"ok.md": {Data: []byte("---\ntitle: Bad\nslug: Hello_World\n---\nBody.\n")},
	})
	if err == nil || !strings.Contains(err.Error(), "invalid slug") {
		t.Fatalf("invalid slug: %v", err)
	}
}

func TestXSSOmittedAndLocaleTagFilters(t *testing.T) {
	col, err := LoadFS(fstest.MapFS{
		"safe.md": {Data: []byte("---\ntitle: Safe\ndate: 2026-02-02\nlocale: bn\ntags: [sec]\n---\n**bold**\n\n<script>alert(1)</script>\n\n[x](javascript:alert(1))\n")},
		"en.md":   {Data: []byte("---\ntitle: English\ndate: 2026-03-03\nlocale: en\ntags: [sec, site]\n---\nEnglish body.\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := col.BySlug("safe")
	html := string(doc.HTML)
	if strings.Contains(html, "<script") || strings.Contains(html, "javascript:") {
		t.Fatalf("unsafe html: %s", html)
	}
	if !strings.Contains(html, "<strong>bold</strong>") {
		t.Fatalf("missing markdown: %s", html)
	}
	if got := col.ByLocale("bn"); len(got) != 1 || got[0].Slug != "safe" {
		t.Fatalf("locale: %#v", got)
	}
	if got := col.ByTag("site"); len(got) != 1 || got[0].Slug != "en" {
		t.Fatalf("tag: %#v", got)
	}
}

func TestJSONFrontmatterAndIndexSlug(t *testing.T) {
	col, err := LoadFS(fstest.MapFS{
		"hello-world/index.md": {Data: []byte("---\n{\"title\":\"JSON Post\",\"date\":\"2026-04-05\",\"tags\":[\"json\"]}\n---\nJSON body.\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, ok := col.BySlug("hello-world")
	if !ok || doc.Title != "JSON Post" || doc.Date.Format("2006-01-02") != "2026-04-05" {
		t.Fatalf("json doc: %#v %v", doc, ok)
	}
}

func TestSecurityArticleAllowsJavascriptProse(t *testing.T) {
	col, err := LoadFS(fstest.MapFS{
		"xss-notes.md": {Data: []byte("---\ntitle: XSS Notes\n---\nDiscuss javascript:alert(1) in prose.\n\n```html\n<a href=\"javascript:alert(1)\">x</a>\n```\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, ok := col.BySlug("xss-notes")
	if !ok {
		t.Fatal("missing security article")
	}
	html := string(doc.HTML)
	if !strings.Contains(html, "javascript:alert(1)") {
		t.Fatalf("prose/code mention missing: %s", html)
	}
	if strings.Contains(html, "<script") || strings.Contains(strings.ToLower(html), `href="javascript:`) || strings.Contains(strings.ToLower(html), `href='javascript:`) {
		t.Fatalf("unsafe html: %s", html)
	}
}

func TestJavascriptLinksRejected(t *testing.T) {
	col, err := LoadFS(fstest.MapFS{
		"link.md": {Data: []byte("---\ntitle: Link\n---\n[click](javascript:alert(1))\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := col.BySlug("link")
	html := strings.ToLower(string(doc.HTML))
	if strings.Contains(html, `href="javascript:`) || strings.Contains(html, `href='javascript:`) || strings.Contains(html, "href=javascript:") {
		t.Fatalf("javascript href survived: %s", doc.HTML)
	}

	if _, err := extractArticleHTML([]byte(`<article><h1>T</h1><p><a href="javascript:alert(1)">x</a></p></article>`)); err == nil {
		t.Fatal("expected href javascript rejection")
	}
	if _, err := extractArticleHTML([]byte(`<article><h1>T</h1><p><a HREF = ' javascript:alert(1) '>x</a></p></article>`)); err == nil {
		t.Fatal("expected spaced href javascript rejection")
	}
	if _, err := extractArticleHTML([]byte(`<article><h1>T</h1><p>Discuss javascript:alert(1) here.</p></article>`)); err != nil {
		t.Fatalf("prose javascript rejected: %v", err)
	}
	if _, err := extractArticleHTML([]byte(`<article><h1>T</h1><img src="javascript:alert(1)"></article>`)); err == nil {
		t.Fatal("expected src javascript rejection")
	}
	if _, err := extractArticleHTML([]byte(`<article><h1>T</h1><form action="javascript:alert(1)"></form></article>`)); err == nil {
		t.Fatal("expected action javascript rejection")
	}
	if _, err := extractArticleHTML([]byte(`<article><h1>T</h1><p data-href="javascript:alert(1)">ok</p></article>`)); err != nil {
		t.Fatalf("data-href should not match href: %v", err)
	}
}

func TestLocaleScopedSlugs(t *testing.T) {
	col, err := LoadFS(fstest.MapFS{
		"en/post.md":  {Data: []byte("---\ntitle: English Post\nlocale: en\ndate: 2026-01-02\n---\nEnglish body.\n")},
		"fr/post.md":  {Data: []byte("---\ntitle: French Post\nlocale: fr\ndate: 2026-01-01\n---\nFrench body.\n")},
		"bn/other.md": {Data: []byte("---\ntitle: Other\nlocale: bn\n---\nOther body.\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if col.Len() != 3 {
		t.Fatalf("len=%d", col.Len())
	}
	en, ok := col.ByLocaleSlug("en", "post")
	if !ok || en.Title != "English Post" || en.Locale != "en" {
		t.Fatalf("en post: %#v %v", en, ok)
	}
	fr, ok := col.ByLocaleSlug("fr", "post")
	if !ok || fr.Title != "French Post" || fr.Locale != "fr" {
		t.Fatalf("fr post: %#v %v", fr, ok)
	}
	if _, ok := col.ByLocaleSlug("de", "post"); ok {
		t.Fatal("missing locale should not match")
	}
	shared, ok := col.BySlug("post")
	if !ok || shared.Locale != "en" || shared.Title != "English Post" {
		t.Fatalf("BySlug prefers en: %#v %v", shared, ok)
	}
	only, ok := col.BySlug("other")
	if !ok || only.Locale != "bn" {
		t.Fatalf("unique slug: %#v %v", only, ok)
	}

	noEN, err := LoadFS(fstest.MapFS{
		"fr/post.md": {Data: []byte("---\ntitle: French Post\nlocale: fr\n---\nFrench body.\n")},
		"bn/post.md": {Data: []byte("---\ntitle: Bangla Post\nlocale: bn\n---\nBangla body.\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	picked, ok := noEN.BySlug("post")
	if !ok || picked.Locale != "bn" {
		t.Fatalf("BySlug lexicographic locale: %#v %v", picked, ok)
	}

	_, err = LoadFS(fstest.MapFS{
		"a.md": {Data: []byte("---\ntitle: A\nslug: same\nlocale: en\n---\nBody A.\n")},
		"b.md": {Data: []byte("---\ntitle: B\nslug: same\nlocale: en\n---\nBody B.\n")},
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate slug") {
		t.Fatalf("same-locale duplicate: %v", err)
	}
}

func TestCompileFSAliasAndNilFS(t *testing.T) {
	if _, err := LoadFS(nil); err == nil {
		t.Fatal("expected nil fs error")
	}
	col, err := CompileFS(fstest.MapFS{
		"one.md": {Data: []byte("---\ntitle: One\n---\nOnly post.\n")},
	})
	if err != nil || col.Len() != 1 {
		t.Fatalf("compilefs: %v %#v", err, col)
	}
}

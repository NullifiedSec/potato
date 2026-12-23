package content_test

import (
	"context"
	"embed"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/NullifiedSec/potato"
	"github.com/NullifiedSec/potato/content"
	"github.com/NullifiedSec/potato/delivery"
	"github.com/a-h/templ"
)

//go:embed testdata/blog/*.md
var blogFS embed.FS

func TestExternalLoadEmbedAndMapFS(t *testing.T) {
	col, err := content.LoadFS(blogFS)
	if err != nil {
		t.Fatal(err)
	}
	if col.Len() != 3 {
		t.Fatalf("embed len=%d", col.Len())
	}
	list := col.List()
	if list[0].Slug != "hello-potato" || list[1].Slug != "older-notes" || list[2].Slug != "xss-attempt" {
		t.Fatalf("embed order: %s %s %s", list[0].Slug, list[1].Slug, list[2].Slug)
	}
	if _, ok := col.BySlug("draft-secret"); ok {
		t.Fatal("draft visible")
	}

	mapped, err := content.LoadFS(fstest.MapFS{
		"testdata/blog/hello-potato.md": {Data: mustRead(t, "testdata/blog/hello-potato.md")},
		"testdata/blog/older-notes.md":  {Data: mustRead(t, "testdata/blog/older-notes.md")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if mapped.Len() != 2 || mapped.List()[0].Title != "Hello Potato" {
		t.Fatalf("mapfs: %#v", mapped.List())
	}
}

func TestExternalDraftsAndIsolation(t *testing.T) {
	col, err := content.LoadFS(blogFS, content.IncludeDrafts())
	if err != nil {
		t.Fatal(err)
	}
	doc, ok := col.BySlug("draft-secret")
	if !ok || !doc.Draft || !strings.Contains(string(doc.HTML), "DraftSecretMarker") {
		t.Fatalf("draft: %#v %v", doc, ok)
	}
	listed := col.List()
	listed[0].Title = "mutated"
	if col.List()[0].Title == "mutated" {
		t.Fatal("list mutation leaked")
	}
}

func TestExternalXSSSafety(t *testing.T) {
	col, err := content.LoadFS(blogFS)
	if err != nil {
		t.Fatal(err)
	}
	doc, ok := col.BySlug("xss-attempt")
	if !ok {
		t.Fatal("missing xss fixture")
	}
	html := string(doc.HTML)
	if strings.Contains(html, "<script") || strings.Contains(html, "javascript:") || strings.Contains(html, `alert("xss")`) && strings.Contains(html, "<script") {
		t.Fatalf("xss leaked: %s", html)
	}
	if strings.Contains(html, "<script") {
		t.Fatalf("script tag present: %s", html)
	}
}

func TestExternalPotatoAppBlog(t *testing.T) {
	col, err := content.LoadFS(blogFS)
	if err != nil {
		t.Fatal(err)
	}
	app, err := potato.New(potato.Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Page(potato.Page{
		ID:      "blog",
		Pattern: "/en/blog",
		Render: func(_ *http.Request, _ delivery.Profile) templ.Component {
			return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
				var b strings.Builder
				b.WriteString("<!DOCTYPE html><html><body><h1>Blog</h1><ul>")
				for _, doc := range col.List() {
					b.WriteString(`<li><a href="/en/blog/` + templ.EscapeString(doc.Slug) + `">` + templ.EscapeString(doc.Title) + `</a>`)
					if doc.Summary != "" {
						b.WriteString(" — " + templ.EscapeString(doc.Summary))
					}
					b.WriteString("</li>")
				}
				b.WriteString("</ul></body></html>")
				_, err := io.WriteString(w, b.String())
				return err
			})
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Page(potato.Page{
		ID:      "article",
		Pattern: "/en/blog/{slug}",
		Render: func(r *http.Request, _ delivery.Profile) templ.Component {
			return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
				doc, ok := col.BySlug(r.PathValue("slug"))
				if !ok {
					_, err := io.WriteString(w, "<!DOCTYPE html><html><body><p>missing</p></body></html>")
					return err
				}
				_, err := io.WriteString(w, "<!DOCTYPE html><html><body><article><h1>"+templ.EscapeString(doc.Title)+"</h1>"+string(doc.HTML)+"</article></body></html>")
				return err
			})
		},
	}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}

	list := httptest.NewRecorder()
	h.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/en/blog", nil))
	if list.Code != 200 || !strings.Contains(list.Body.String(), "Hello Potato") || strings.Contains(list.Body.String(), "Draft Secret") {
		t.Fatalf("blog list: %d %s", list.Code, list.Body.String())
	}

	article := httptest.NewRecorder()
	h.ServeHTTP(article, httptest.NewRequest(http.MethodGet, "/en/blog/hello-potato", nil))
	if article.Code != 200 || !strings.Contains(article.Body.String(), "<strong>Potato</strong>") {
		t.Fatalf("article: %d %s", article.Code, article.Body.String())
	}

	xss := httptest.NewRecorder()
	h.ServeHTTP(xss, httptest.NewRequest(http.MethodGet, "/en/blog/xss-attempt", nil))
	body := xss.Body.String()
	if xss.Code != 200 || strings.Contains(body, "<script>alert") || strings.Contains(body, "javascript:") {
		t.Fatalf("xss article: %d %s", xss.Code, body)
	}

	missing := httptest.NewRecorder()
	h.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/en/blog/draft-secret", nil))
	if missing.Code != 200 || !strings.Contains(missing.Body.String(), "missing") {
		t.Fatalf("draft route: %d %s", missing.Code, missing.Body.String())
	}
}

func mustRead(t *testing.T, name string) []byte {
	t.Helper()
	data, err := blogFS.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

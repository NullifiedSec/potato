// Package api exposes an opt-in, read-only projection of the active content.
package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/routing"
)

const Prefix = "/api/v1"
const MaxPage = 50

type Article struct {
	ID          string     `json:"id"`
	Locale      string     `json:"locale"`
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	Author      string     `json:"author,omitempty"`
	URL         string     `json:"url"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
}
type Page struct {
	Items  []Article `json:"items"`
	Limit  int       `json:"limit"`
	Offset int       `json:"offset"`
	Next   string    `json:"next,omitempty"`
}
type Locale struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Direction string `json:"direction"`
}
type Problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
}

func IsPath(path string) bool {
	_, p := privacy.Split(path)
	return p == Prefix || strings.HasPrefix(p, Prefix+"/")
}
func WriteProblem(w http.ResponseWriter, r *http.Request, status int, detail string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Del("Content-Encoding")
	w.Header().Del("ETag")
	w.Header().Del("Link")
	writeJSON(w, r, status, "application/problem+json", Problem{"about:blank", http.StatusText(status), status, detail})
}
func writeJSON(w http.ResponseWriter, r *http.Request, status int, kind string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "Internal Server Error", 500)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(b)
	}
}
func project(r *http.Request, e *content.Entry) Article {
	var date *time.Time
	if e.Window.PublishAt != nil {
		utc := e.Window.PublishAt.UTC()
		date = &utc
	}
	return Article{e.ID, e.Locale, e.Title, e.Description, e.Author, privacy.Link(r.Context(), e.URL()), date}
}

type handler struct {
	bundle *content.Bundle
	now    func() time.Time
	spec   []byte
}
type operation struct {
	path, id, summary, response string
	params                      []parameter
	run                         func(*handler, http.ResponseWriter, *http.Request)
}
type parameter struct {
	Name        string         `json:"name"`
	In          string         `json:"in"`
	Required    bool           `json:"required"`
	Description string         `json:"description,omitempty"`
	Schema      map[string]any `json:"schema"`
}

var slug = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func operations() []operation {
	locale := parameter{"locale", "path", true, "Canonical locale code", map[string]any{"type": "string", "enum": content.Locales()}}
	limit := parameter{"limit", "query", false, "Maximum items", map[string]any{"type": "integer", "minimum": 1, "maximum": MaxPage, "default": 20}}
	offset := parameter{"offset", "query", false, "Offset within currently visible results", map[string]any{"type": "integer", "minimum": 0, "maximum": 10000, "default": 0}}
	id := parameter{"id", "path", true, "Article slug", map[string]any{"type": "string", "maxLength": 100, "pattern": slug.String()}}
	query := parameter{"q", "query", true, "Exact-word AND query; maximum 256 UTF-8 bytes and 12 normalized terms", map[string]any{"type": "string", "minLength": 1, "maxLength": 256}}
	return []operation{
		{"/locales", "listLocales", "Supported locales", "Locales", nil, (*handler).locales},
		{"/{locale}/articles", "listArticles", "List discoverable articles", "Page", []parameter{locale, limit, offset}, (*handler).list},
		{"/{locale}/articles/{id}", "getArticle", "Get a visible article by slug", "Article", []parameter{locale, id}, (*handler).detail},
		{"/{locale}/search", "searchArticles", "Search discoverable articles (first 50 matches)", "Page", []parameter{locale, query, limit, offset}, (*handler).search},
	}
}

// The same operation registry drives dispatch and OpenAPI. GET also supports
// HEAD. A private sub-mux is never allowed to redirect ambiguous paths.
func New(bundle *content.Bundle, now func() time.Time) http.Handler {
	return NewWithDocs(bundle, now, nil)
}

type Registered struct {
	http.Handler
	contracts []routing.Contract
}

func (r *Registered) Contracts() []routing.Contract {
	return append([]routing.Contract(nil), r.contracts...)
}
func NewWithDocs(bundle *content.Bundle, now func() time.Time, js []byte) *Registered {
	spec, err := Spec()
	if err != nil {
		panic(err)
	}
	h := &handler{bundle, now, spec}
	mux := routing.New(true)
	for _, op := range operations() {
		mux.Must(op.contract(), func(w http.ResponseWriter, r *http.Request) {
			h.dispatch(w, r, op.params, func() { op.run(h, w, r) })
		})
	}
	mux.Must(routing.Contract{ID: "api.openapi", Pattern: Prefix + "/openapi.json", Kind: routing.API, Cache: routing.NoStore, Scope: routing.AllPrivacy}, func(w http.ResponseWriter, r *http.Request) {
		h.dispatch(w, r, nil, func() {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", strconv.Itoa(len(h.spec)))
			if r.Method != http.MethodHead {
				_, _ = w.Write(h.spec)
			}
		})
	})
	registerDocs(mux, h, js)
	return &Registered{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Add("Vary", "Accept-Encoding")
		_, pattern := mux.Handler(r)
		if pattern == "" {
			WriteProblem(w, r, 404, "Endpoint not found.")
			return
		}
		mux.ServeHTTP(w, r)
	}), contracts: mux.Contracts()}
}
func (h *handler) dispatch(w http.ResponseWriter, r *http.Request, params []parameter, run func()) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		WriteProblem(w, r, 405, "Only GET and HEAD are supported.")
		return
	}
	if _, ok := delivery.EncodingFor(r.Header, false, false); !ok {
		// No acceptable representation: do not send an identity-coded problem body.
		w.WriteHeader(http.StatusNotAcceptable)
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		WriteProblem(w, r, 400, "Malformed query string.")
		return
	}
	allowed := map[string]bool{}
	for _, p := range params {
		if p.In == "query" {
			allowed[p.Name] = true
		}
	}
	for key, v := range values {
		if !allowed[key] || len(v) != 1 {
			WriteProblem(w, r, 400, "Unknown or repeated query parameter.")
			return
		}
	}
	for _, p := range params {
		if p.In == "query" && p.Required && !values.Has(p.Name) {
			WriteProblem(w, r, 400, "Required query parameter missing.")
			return
		}
	}
	if locale := r.PathValue("locale"); locale != "" {
		if _, ok := content.Locale(locale); !ok {
			WriteProblem(w, r, 404, "Locale not found.")
			return
		}
		w.Header().Set("Content-Language", locale)
	}
	run()
}
func (h *handler) locales(w http.ResponseWriter, r *http.Request) {
	items := make([]Locale, 0, len(content.Locales()))
	for _, code := range content.Locales() {
		l := content.LabelsFor(code)
		items = append(items, Locale{code, l.Name, l.Direction})
	}
	writeJSON(w, r, 200, "application/json", items)
}
func (h *handler) detail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if len(id) > 100 || !slug.MatchString(id) {
		WriteProblem(w, r, 404, "Article not found.")
		return
	}
	e, ok := h.bundle.Find(r.PathValue("locale"), id, h.now())
	if !ok {
		WriteProblem(w, r, 404, "Article not found.")
		return
	}
	writeJSON(w, r, 200, "application/json", project(r, e))
}
func pageArgs(w http.ResponseWriter, r *http.Request) (int, int, bool) {
	q := r.URL.Query()
	parse := func(name string, defaultValue, min, max int) (int, bool) {
		if !q.Has(name) {
			return defaultValue, true
		}
		s := q.Get(name)
		v, err := strconv.Atoi(s)
		return v, err == nil && strconv.Itoa(v) == s && v >= min && v <= max
	}
	limit, a := parse("limit", 20, 1, MaxPage)
	offset, b := parse("offset", 0, 0, 10000)
	if !a || !b {
		WriteProblem(w, r, 400, "Invalid limit or offset.")
		return 0, 0, false
	}
	return limit, offset, true
}
func nextLink(r *http.Request, limit, offset int) string {
	q := r.URL.Query()
	q.Set("limit", strconv.Itoa(limit))
	q.Set("offset", strconv.Itoa(offset+limit))
	return privacy.Link(r.Context(), r.URL.Path) + "?" + q.Encode()
}
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := pageArgs(w, r)
	if !ok {
		return
	}
	locale, now := r.PathValue("locale"), h.now()
	p := Page{Items: make([]Article, 0, limit), Limit: limit, Offset: offset}
	seen := 0
	for i := range h.bundle.Entries {
		e := &h.bundle.Entries[i]
		if e.Locale != locale || !e.Searchable(now) {
			continue
		}
		if seen < offset {
			seen++
			continue
		}
		if len(p.Items) == limit {
			p.Next = nextLink(r, limit, offset)
			break
		}
		p.Items = append(p.Items, project(r, e))
	}
	writeJSON(w, r, 200, "application/json", p)
}
func (h *handler) search(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := pageArgs(w, r)
	if !ok {
		return
	}
	locale, now := r.PathValue("locale"), h.now()
	q := r.URL.Query().Get("q")
	if !utf8.ValidString(q) || len(q) > content.MaxQueryBytes {
		WriteProblem(w, r, 400, "Invalid search query.")
		return
	}
	terms := content.TokensFor(locale, q)
	if len(terms) == 0 || len(terms) > content.MaxQueryTerms {
		WriteProblem(w, r, 400, "Invalid search query.")
		return
	}
	p := Page{Items: make([]Article, 0, limit), Limit: limit, Offset: offset}
	results := h.bundle.Search(locale, q, now)
	for i := offset; i < len(results) && len(p.Items) < limit; i++ {
		id := strings.TrimPrefix(results[i].URL, "/"+locale+"/blog/")
		if e, ok := h.bundle.Find(locale, id, now); ok {
			p.Items = append(p.Items, project(r, e))
		}
	}
	if offset+len(p.Items) < len(results) {
		p.Next = nextLink(r, limit, offset)
	}
	writeJSON(w, r, 200, "application/json", p)
}

func (op operation) contract() routing.Contract {
	return routing.Contract{ID: "api." + op.id, Pattern: Prefix + op.path, Kind: routing.API, Cache: routing.NoStore, Scope: routing.AllPrivacy, Content: op.id != "listLocales", Operation: op.id}
}
func validateOperations(ops []operation) error {
	r := routing.New(true)
	ids := map[string]bool{}
	for _, op := range ops {
		if op.run == nil || op.id == "" || op.summary == "" || op.response == "" {
			return fmt.Errorf("incomplete API operation %s", op.id)
		}
		for _, id := range []string{op.id, op.id + "Head"} {
			if ids[id] {
				return fmt.Errorf("duplicate OpenAPI operation %s", id)
			}
			ids[id] = true
		}
		if err := r.Register(op.contract(), func(http.ResponseWriter, *http.Request) {}); err != nil {
			return err
		}
	}
	return nil
}

package routing

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func sample(id, pattern string) Contract {
	return Contract{ID: id, Pattern: pattern, Kind: SSR, Cache: NoStore, Scope: AllPrivacy}
}
func TestRegistryValidation(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.PathValue("id"))) }
	r := New(false)
	if err := r.Register(sample("page", "GET /x/{id}"), h); err != nil {
		t.Fatal(err)
	}
	for _, c := range []Contract{
		sample("page", "GET /y"), sample("duplicate", "GET /x/{other}"),
		sample("malformed", "GET /x/{"), sample("post", "POST /x"),
		sample("api", "GET /api/v1/hidden"), sample("private", "GET /private/x"), sample("strict", "GET /strict/x"),
		sample("bad/path", "GET /z"), sample("encoded", "GET /%2f"),
		{ID: "unknown", Pattern: "GET /other", Kind: "unknown", Cache: NoStore, Scope: AllPrivacy},
		{ID: "cache", Pattern: "GET /other", Kind: SSR, Cache: FingerprintedCSS, Scope: AllPrivacy},
		{ID: "scope", Pattern: "GET /other", Kind: SSR, Cache: NoStore},
		{ID: "get-body", Pattern: "GET /body", Kind: SSR, Cache: NoStore, Scope: AllPrivacy, MaxBodyBytes: 16},
		{ID: "unbounded", Pattern: "POST /write", Kind: Action, Cache: NoStore, Scope: AllPrivacy},
		{ID: "head", Pattern: "HEAD /head", Kind: SSR, Cache: NoStore, Scope: AllPrivacy},
	} {
		if err := r.Register(c, h); err == nil {
			t.Fatalf("accepted %+v", c)
		}
	}
	post := Contract{ID: "write", Pattern: "POST /write", Kind: Action, Cache: NoStore, Scope: AllPrivacy, MaxBodyBytes: DefaultMaxBodyBytes}
	if err := r.Register(post, h); err != nil {
		t.Fatal(err)
	}
	wild := sample("files", "GET /files/{path...}")
	if err := r.Register(wild, h); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(sample("nil", "GET /nil"), nil); err == nil {
		t.Fatal("accepted nil handler")
	}
	if err := r.Register(sample("other", "GET /other"), h); err != nil {
		t.Fatal(err)
	}
	rows := r.Contracts()
	if len(rows) != 4 || rows[0].ID != "files" {
		t.Fatal(rows)
	}
	rows[0].ID = "changed"
	if r.Contracts()[0].ID != "files" {
		t.Fatal("inventory mutated")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/x/hello", nil))
	if w.Code != 200 || w.Body.String() != "hello" {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestAPIRegistry(t *testing.T) {
	r := New(true)
	h := func(http.ResponseWriter, *http.Request) {}
	c := Contract{ID: "api.first", Pattern: "/api/v1/example", Kind: API, Cache: NoStore, Scope: AllPrivacy, Operation: "example"}
	if err := r.Register(c, h); err != nil {
		t.Fatal(err)
	}
	c.ID = "api.second"
	c.Pattern = "/api/v1/other"
	if err := r.Register(c, h); err == nil {
		t.Fatal("duplicate operation accepted")
	}
	c.Operation = "other"
	c.Pattern = "GET /api/v1/other"
	if err := r.Register(c, h); err == nil {
		t.Fatal("method-bearing API pattern accepted")
	}
}

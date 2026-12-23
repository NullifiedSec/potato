package potato_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NullifiedSec/potato"
	"github.com/NullifiedSec/potato/delivery"
	"github.com/NullifiedSec/potato/privacy"
	"github.com/NullifiedSec/potato/strictjson"
	"github.com/a-h/templ"
)

func TestExternalModuleSurface(t *testing.T) {
	var decoded struct {
		Listen string `json:"listen"`
	}
	if err := strictjson.Decode([]byte(`{"listen":"127.0.0.1:0"}`), &decoded); err != nil {
		t.Fatal(err)
	}
	app, err := potato.New(potato.Config{Listen: decoded.Listen})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Page(potato.Page{
		ID:      "greet",
		Pattern: "/greet/{name}",
		Render: func(r *http.Request, profile delivery.Profile) templ.Component {
			return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
				_, err := io.WriteString(w, string(profile)+":"+privacy.Link(ctx, "/greet/"+r.PathValue("name")))
				return err
			})
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Handle(potato.Route{
		ID:      "save",
		Method:  http.MethodPut,
		Pattern: "/items/{id}",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			_, _ = w.Write([]byte(r.PathValue("id") + "=" + string(body)))
		},
	}); err != nil {
		t.Fatal(err)
	}
	h, err := app.Handler()
	if err != nil {
		t.Fatal(err)
	}
	page := httptest.NewRecorder()
	h.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/private/greet/nia", nil))
	if page.Code != 200 || !strings.Contains(page.Body.String(), "/private/greet/nia") {
		t.Fatalf("external page: %d %s", page.Code, page.Body.String())
	}
	put := httptest.NewRequest(http.MethodPut, "/items/42", strings.NewReader("saved"))
	put.Header.Set("Origin", "http://example.com")
	saved := httptest.NewRecorder()
	h.ServeHTTP(saved, put)
	if saved.Code != 200 || saved.Body.String() != "42=saved" {
		t.Fatalf("external put: %d %s", saved.Code, saved.Body.String())
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := app.NewServer()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	deadline := time.Now().Add(2 * time.Second)
	for srv.Addr() == nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	resp, err := http.Get("http://" + ln.Addr().String() + "/greet/nia")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "greet/nia") {
		t.Fatalf("listener: %d %s", resp.StatusCode, body)
	}
	if err := srv.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

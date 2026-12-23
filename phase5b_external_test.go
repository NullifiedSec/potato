package potato_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NullifiedSec/potato"
)

func TestExternalBindErrorsAndCookies(t *testing.T) {
	type payload struct {
		Title string `json:"title"`
	}
	req := httptest.NewRequest(http.MethodPost, "/notes", strings.NewReader(`{"title":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	got, err := potato.DecodeJSON[payload](req, 64)
	if err != nil || got.Title != "hello" {
		t.Fatalf("decode: %+v %v", got, err)
	}

	bad := httptest.NewRequest(http.MethodPost, "/notes", strings.NewReader(`{"title":"hello","extra":1}`))
	bad.Header.Set("Content-Type", "application/json")
	_, err = potato.DecodeJSON[payload](bad, 64)
	var bind *potato.BindError
	if !errors.As(err, &bind) || bind.Status != http.StatusBadRequest {
		t.Fatalf("unknown field: %v", err)
	}

	formReq := httptest.NewRequest(http.MethodPost, "/notes", strings.NewReader("title=hello&n=4"))
	formReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	form, err := potato.ParseForm(formReq, 64)
	if err != nil || potato.FormString(form, "title") != "hello" {
		t.Fatalf("form: %v %v", form, err)
	}
	n, err := potato.FormInt(form, "n")
	if err != nil || n != 4 {
		t.Fatalf("form int: %d %v", n, err)
	}

	jsonReq := httptest.NewRequest(http.MethodGet, "/notes/1", nil)
	jsonReq.Header.Set("Accept", "application/json")
	jsonRec := httptest.NewRecorder()
	potato.WriteError(jsonRec, jsonReq, potato.UnprocessableEntity("invalid", map[string]string{"title": "required"}))
	if jsonRec.Code != 422 || jsonRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("json error: %d", jsonRec.Code)
	}
	var body potato.HTTPError
	if err := json.Unmarshal(jsonRec.Body.Bytes(), &body); err != nil || body.Fields["title"] != "required" {
		t.Fatalf("json error body: %+v %v", body, err)
	}

	htmlReq := httptest.NewRequest(http.MethodGet, "/notes/1", nil)
	htmlReq.Header.Set("Accept", "text/html")
	htmlRec := httptest.NewRecorder()
	potato.WriteError(htmlRec, htmlReq, potato.InternalError())
	if htmlRec.Code != 500 || strings.Contains(htmlRec.Body.String(), "panic") {
		t.Fatalf("html 500: %s", htmlRec.Body.String())
	}

	key := bytesOf(7)
	codec, err := potato.NewCookieCodec(key)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	codec.SetSigned(rec, "sid", "abc", potato.CookieOptions{})
	ck := rec.Result().Cookies()[0]
	if !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" {
		t.Fatalf("cookie defaults: %+v", ck)
	}
	read := httptest.NewRequest(http.MethodGet, "/", nil)
	read.AddCookie(ck)
	val, err := codec.ReadSigned(read, "sid")
	if err != nil || val != "abc" {
		t.Fatalf("cookie read: %q %v", val, err)
	}
	if _, err := codec.ReadSigned(httptest.NewRequest(http.MethodGet, "/", nil), "sid"); !errors.Is(err, potato.ErrCookieNotFound) {
		t.Fatalf("missing cookie: %v", err)
	}
}

func bytesOf(b byte) []byte {
	out := make([]byte, 32)
	for i := range out {
		out[i] = b
	}
	return out
}

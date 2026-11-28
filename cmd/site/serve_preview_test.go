package main

import (
	"crypto/sha256"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProtectedPreviewHandler(t *testing.T) {
	password := strings.Repeat("x", 40)
	h := previewHandler([]byte("private-marker"), "ar", sha256.Sum256([]byte(password)))
	for _, tc := range []struct {
		method, path, user, pass string
		code                     int
		body                     bool
	}{
		{"GET", "https://127.0.0.1/", "", "", 401, false},
		{"GET", "https://127.0.0.1/", "preview", "wrong", 401, false},
		{"GET", "https://127.0.0.1/", "preview", password, 200, true},
		{"HEAD", "https://127.0.0.1/", "preview", password, 200, false},
		{"GET", "https://127.0.0.1/?token=x", "preview", password, 404, false},
		{"GET", "https://127.0.0.1/other", "preview", password, 404, false},
		{"POST", "https://127.0.0.1/", "preview", password, 405, false},
		{"GET", "http://127.0.0.1/", "preview", password, 400, false},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.RequestURI = r.URL.RequestURI() // Simulate actual origin-form HTTP requests.
		if tc.user != "" {
			r.SetBasicAuth(tc.user, tc.pass)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code || strings.Contains(w.Body.String(), "private-marker") != tc.body || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" || w.Header().Get("Set-Cookie") != "" {
			t.Fatal(tc, w.Code, w.Header(), w.Body.String())
		}
	}
	r := httptest.NewRequest("GET", "https://127.0.0.1/", nil)
	r.SetBasicAuth("preview", password)
	r.Header.Add("Authorization", r.Header.Get("Authorization"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("duplicate credential")
	}
}
func TestPreviewConfiguration(t *testing.T) {
	for _, a := range []string{"0.0.0.0:8080", "localhost:8080", "192.0.2.1:8080", "127.0.0.1:-1"} {
		if previewAddress(a) == nil {
			t.Fatal(a)
		}
	}
	for _, a := range []string{"127.0.0.1:0", "[::1]:8080"} {
		if err := previewAddress(a); err != nil {
			t.Fatal(a, err)
		}
	}
	path := filepath.Join(t.TempDir(), "password")
	password := strings.Repeat("x", 40)
	if err := os.WriteFile(path, []byte(password+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := previewPassword(path); err != nil || got != sha256.Sum256([]byte(password)) {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := previewPassword(path); err == nil {
		t.Fatal("public password file accepted")
	}
}

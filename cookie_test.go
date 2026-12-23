package potato

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func testKey(b byte) []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = b
	}
	return key
}

func TestCookieSignReadDefaults(t *testing.T) {
	codec, err := NewCookieCodec(testKey(1))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	codec.SetSigned(rec, "session", "nia", CookieOptions{})
	res := rec.Result()
	cookies := res.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies: %v", cookies)
	}
	ck := cookies[0]
	if !ck.HttpOnly || ck.Path != "/" || ck.SameSite != http.SameSiteLaxMode {
		t.Fatalf("defaults: %+v", ck)
	}
	if ck.Value == "nia" || !strings.Contains(ck.Value, ".") {
		t.Fatalf("unsigned value: %s", ck.Value)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(ck)
	got, err := codec.ReadSigned(req, "session")
	if err != nil || got != "nia" {
		t.Fatalf("read: %q %v", got, err)
	}

	emptyRec := httptest.NewRecorder()
	codec.SetSigned(emptyRec, "session", "", CookieOptions{})
	emptyReq := httptest.NewRequest(http.MethodGet, "/", nil)
	emptyReq.AddCookie(emptyRec.Result().Cookies()[0])
	empty, err := codec.ReadSigned(emptyReq, "session")
	if err != nil || empty != "" {
		t.Fatalf("empty value: %q %v", empty, err)
	}

	_, err = codec.ReadSigned(httptest.NewRequest(http.MethodGet, "/", nil), "session")
	if !errors.Is(err, ErrCookieNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestCookieTamperAndRotation(t *testing.T) {
	oldCodec, err := NewCookieCodec(testKey(1))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	oldCodec.SetSigned(rec, "session", "nia", CookieOptions{Secure: true, Path: "/app"})
	ck := rec.Result().Cookies()[0]
	if !ck.Secure || ck.Path != "/app" {
		t.Fatalf("opts: %+v", ck)
	}

	tampered := *ck
	tampered.Value = ck.Value[:len(ck.Value)-2] + "xx"
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&tampered)
	if _, err := oldCodec.ReadSigned(req, "session"); !errors.Is(err, ErrCookieInvalid) {
		t.Fatalf("tamper: %v", err)
	}

	swapped := *ck
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "other", Value: swapped.Value})
	rotated, err := NewCookieCodec(testKey(2), testKey(1))
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(ck)
	got, err := rotated.ReadSigned(req, "session")
	if err != nil || got != "nia" {
		t.Fatalf("rotation read: %q %v", got, err)
	}

	fresh := httptest.NewRecorder()
	rotated.SetSigned(fresh, "session", "nia", CookieOptions{})
	newCookie := fresh.Result().Cookies()[0]
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(newCookie)
	if _, err := oldCodec.ReadSigned(req, "session"); !errors.Is(err, ErrCookieInvalid) {
		t.Fatalf("old key accepted new cookie: %v", err)
	}

	dropped, err := NewCookieCodec(testKey(2))
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(ck)
	if _, err := dropped.ReadSigned(req, "session"); !errors.Is(err, ErrCookieInvalid) {
		t.Fatalf("retired key: %v", err)
	}
}

func TestCookieTooLargeAndBadKeys(t *testing.T) {
	if _, err := NewCookieCodec([]byte("short")); err == nil {
		t.Fatal("short key")
	}
	if _, err := NewCookieCodec(testKey(1), []byte("short")); err == nil {
		t.Fatal("short previous")
	}
	codec, err := NewCookieCodec(testKey(1))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	codec.SetSigned(rec, "session", strings.Repeat("a", 4096), CookieOptions{})
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("oversized cookie written")
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: strings.Repeat("a", 4097)})
	if _, err := codec.ReadSigned(req, "session"); !errors.Is(err, ErrCookieTooLarge) {
		t.Fatalf("too large: %v", err)
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: "not-a-signed-cookie"})
	if _, err := codec.ReadSigned(req, "session"); !errors.Is(err, ErrCookieInvalid) {
		t.Fatalf("malformed: %v", err)
	}
}

func TestCookieRace(t *testing.T) {
	codec, err := NewCookieCodec(testKey(3), testKey(4))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	codec.SetSigned(rec, "session", "nia", CookieOptions{})
	ck := rec.Result().Cookies()[0]

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out := httptest.NewRecorder()
			codec.SetSigned(out, "session", "nia", CookieOptions{})
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.AddCookie(ck)
			got, err := codec.ReadSigned(req, "session")
			if err != nil || got != "nia" {
				t.Errorf("race: %q %v", got, err)
			}
		}()
	}
	wg.Wait()
}

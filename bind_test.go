package potato

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type bindPayload struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func jsonRequest(body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func formRequest(body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func TestDecodeJSONValidAndStrict(t *testing.T) {
	got, err := DecodeJSON[bindPayload](jsonRequest(`{"name":"nia","count":2}`), 64)
	if err != nil || got.Name != "nia" || got.Count != 2 {
		t.Fatalf("valid: %+v %v", got, err)
	}

	cases := []string{
		`{"name":"nia","unknown":true}`,
		`{"name":"nia"} {}`,
		`{"name":"nia","NAME":"other"}`,
		`{"name":"nia","name":"other"}`,
		`{"name":`,
		``,
	}
	for _, body := range cases {
		_, err := DecodeJSON[bindPayload](jsonRequest(body), 128)
		var be *BindError
		if !errors.As(err, &be) || be.Status != http.StatusBadRequest {
			t.Fatalf("expected 400 for %q, got %v", body, err)
		}
	}

	r := jsonRequest(`{"name":"nia"}`)
	r.Header.Set("Content-Type", "text/plain")
	_, err = DecodeJSON[bindPayload](r, 64)
	var be *BindError
	if !errors.As(err, &be) || be.Status != http.StatusBadRequest {
		t.Fatalf("content type: %v", err)
	}
}

func TestDecodeJSONOversized(t *testing.T) {
	body := `{"name":"` + strings.Repeat("a", 64) + `"}`
	_, err := DecodeJSON[bindPayload](jsonRequest(body), 16)
	var be *BindError
	if !errors.As(err, &be) || be.Status != http.StatusRequestEntityTooLarge || be.Code != codeBodyTooLarge {
		t.Fatalf("oversized: %v", err)
	}

	r := jsonRequest(`{"name":"nia"}`)
	r.ContentLength = 100
	_, err = DecodeJSON[bindPayload](r, 16)
	if !errors.As(err, &be) || be.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("content-length: %v", err)
	}
}

func TestParseFormAndHelpers(t *testing.T) {
	form, err := ParseForm(formRequest("name=nia&count=7&count=8"), 64)
	if err != nil {
		t.Fatal(err)
	}
	if FormString(form, "name") != "nia" {
		t.Fatalf("string: %q", FormString(form, "name"))
	}
	n, err := FormInt(form, "count")
	if err != nil || n != 7 {
		t.Fatalf("int: %d %v", n, err)
	}
	if _, err := FormInt(form, "missing"); err == nil {
		t.Fatal("missing int")
	}
	if _, err := FormInt(url.Values{"count": {"nope"}}, "count"); err == nil {
		t.Fatal("invalid int")
	}

	_, err = ParseForm(formRequest("name=%zz"), 64)
	var be *BindError
	if !errors.As(err, &be) || be.Status != http.StatusBadRequest {
		t.Fatalf("bad form: %v", err)
	}

	_, err = ParseForm(formRequest("name="+strings.Repeat("a", 64)), 8)
	if !errors.As(err, &be) || be.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized form: %v", err)
	}

	r := formRequest("name=nia")
	r.Header.Set("Content-Type", "application/json")
	_, err = ParseForm(r, 64)
	if !errors.As(err, &be) || be.Status != http.StatusBadRequest {
		t.Fatalf("form content type: %v", err)
	}
}

func TestValidationErrors(t *testing.T) {
	var errs ValidationErrors
	errs = errs.Add("name", "required").Add("name", "ignored").Add("count", "integer")
	if errs.Error() != "count: integer; name: required" {
		t.Fatalf("error text: %s", errs.Error())
	}
	if errs.Err() == nil {
		t.Fatal("expected validation error")
	}
	if (ValidationErrors{}).Err() != nil {
		t.Fatal("empty validation")
	}
}

func TestBindRace(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := DecodeJSON[bindPayload](jsonRequest(`{"name":"nia","count":1}`), 64)
			if err != nil || got.Name != "nia" {
				t.Errorf("json race: %+v %v", got, err)
			}
			form, err := ParseForm(formRequest("name=nia&count=3"), 64)
			if err != nil || FormString(form, "name") != "nia" {
				t.Errorf("form race: %v %v", form, err)
			}
		}()
	}
	wg.Wait()
}

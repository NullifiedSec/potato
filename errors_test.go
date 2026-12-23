package potato

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestWriteErrorJSONAndHTML(t *testing.T) {
	jsonReq := httptest.NewRequest(http.MethodGet, "/missing", nil)
	jsonReq.Header.Set("Accept", "application/json")
	jsonRec := httptest.NewRecorder()
	WriteError(jsonRec, jsonReq, NotFound("no such item"))
	if jsonRec.Code != 404 || jsonRec.Header().Get("Content-Type") != "application/json" || jsonRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("json headers: %d %v", jsonRec.Code, jsonRec.Header())
	}
	var body HTTPError
	if err := json.Unmarshal(jsonRec.Body.Bytes(), &body); err != nil || body.Message != "no such item" || body.Code != codeNotFound {
		t.Fatalf("json body: %+v %v", body, err)
	}

	htmlReq := httptest.NewRequest(http.MethodGet, "/missing", nil)
	htmlReq.Header.Set("Accept", "text/html")
	htmlRec := httptest.NewRecorder()
	WriteError(htmlRec, htmlReq, BadRequest(`<script>alert(1)</script>`))
	if htmlRec.Code != 400 || !strings.HasPrefix(htmlRec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("html headers: %d %s", htmlRec.Code, htmlRec.Header().Get("Content-Type"))
	}
	if strings.Contains(htmlRec.Body.String(), "<script>alert(1)</script>") || !strings.Contains(htmlRec.Body.String(), "&lt;script&gt;") {
		t.Fatalf("html escaped: %s", htmlRec.Body.String())
	}

	pref := httptest.NewRequest(http.MethodGet, "/x", nil)
	pref.Header.Set("Accept", "text/html, application/json;q=0.9")
	prefRec := httptest.NewRecorder()
	WriteError(prefRec, pref, BadRequest("nope"))
	if !strings.HasPrefix(prefRec.Header().Get("Content-Type"), "text/html") {
		t.Fatal("html preferred")
	}

	jsonPref := httptest.NewRequest(http.MethodGet, "/x", nil)
	jsonPref.Header.Set("Accept", "text/html;q=0.8, application/json")
	jsonPrefRec := httptest.NewRecorder()
	WriteError(jsonPrefRec, jsonPref, BadRequest("nope"))
	if jsonPrefRec.Header().Get("Content-Type") != "application/json" {
		t.Fatal("json preferred")
	}
}

func TestWriteErrorValidationAndBind(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/items", nil)
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	WriteError(rec, req, UnprocessableEntity("check fields", map[string]string{"name": "<bad>"}))
	if rec.Code != 422 {
		t.Fatalf("422: %d", rec.Code)
	}
	var body HTTPError
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Fields["name"] != "<bad>" {
		t.Fatalf("fields: %+v %v", body, err)
	}

	htmlReq := httptest.NewRequest(http.MethodPost, "/items", nil)
	htmlReq.Header.Set("Accept", "text/html")
	htmlRec := httptest.NewRecorder()
	WriteError(htmlRec, htmlReq, ValidationErrors{"name": "<bad>"})
	if htmlRec.Code != 422 || strings.Contains(htmlRec.Body.String(), "<bad>") || !strings.Contains(htmlRec.Body.String(), "&lt;bad&gt;") {
		t.Fatalf("html fields: %s", htmlRec.Body.String())
	}

	bindRec := httptest.NewRecorder()
	WriteError(bindRec, req, &BindError{Status: http.StatusRequestEntityTooLarge, Code: codeBodyTooLarge, Message: msgBodyTooLarge, err: errors.New("http: request body too large")})
	if bindRec.Code != 413 || strings.Contains(bindRec.Body.String(), "http:") {
		t.Fatalf("bind: %d %s", bindRec.Code, bindRec.Body.String())
	}
}

func TestWriteErrorRedacts5xx(t *testing.T) {
	secret := "pq: password authentication failed for user potato"
	for _, accept := range []string{"application/json", "text/html"} {
		req := httptest.NewRequest(http.MethodGet, "/boom", nil)
		req.Header.Set("Accept", accept)
		rec := httptest.NewRecorder()
		WriteError(rec, req, errors.New(secret))
		if rec.Code != 500 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s status: %d", accept, rec.Code)
		}
		if strings.Contains(rec.Body.String(), secret) || strings.Contains(rec.Body.String(), "password") {
			t.Fatalf("%s leaked: %s", accept, rec.Body.String())
		}

		wrapped := httptest.NewRecorder()
		WriteError(wrapped, req, &HTTPError{Status: 503, Code: "db", Message: secret, Fields: map[string]string{"dsn": secret}})
		if wrapped.Code != 503 || strings.Contains(wrapped.Body.String(), secret) {
			t.Fatalf("%s wrapped leak: %d %s", accept, wrapped.Code, wrapped.Body.String())
		}
	}

	headReq := httptest.NewRequest(http.MethodHead, "/boom", nil)
	headReq.Header.Set("Accept", "application/json")
	headRec := httptest.NewRecorder()
	WriteError(headRec, headReq, InternalError())
	if headRec.Code != 500 || headRec.Body.Len() != 0 {
		t.Fatal("HEAD body")
	}
}

func TestWriteErrorRace(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/x", nil)
			if i%2 == 0 {
				req.Header.Set("Accept", "application/json")
			} else {
				req.Header.Set("Accept", "text/html")
			}
			rec := httptest.NewRecorder()
			WriteError(rec, req, BadRequest("nope"))
			if rec.Code != 400 {
				t.Errorf("race status %d", rec.Code)
			}
		}(i)
	}
	wg.Wait()
}

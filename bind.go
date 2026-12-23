package potato

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/NullifiedSec/potato/strictjson"
)

const (
	codeBadJSON      = "bad_json"
	codeBadForm      = "bad_form"
	codeBodyTooLarge = "body_too_large"
	msgBadJSON       = "Invalid JSON"
	msgBadForm       = "Invalid form"
	msgBodyTooLarge  = "Request body too large"
)

// BindError is a typed request-decoding failure. Status is 400 for malformed
// input and 413 when the body exceeds the caller-supplied bound.
type BindError struct {
	Status  int
	Code    string
	Message string
	err     error
}

func (e *BindError) Error() string {
	if e == nil {
		return "bind error"
	}
	if e.err != nil {
		return e.Message + ": " + e.err.Error()
	}
	return e.Message
}

func (e *BindError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

// ValidationErrors collects field-level problems for a 422 response.
type ValidationErrors map[string]string

func (e ValidationErrors) Error() string {
	if len(e) == 0 {
		return "validation failed"
	}
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+e[k])
	}
	return strings.Join(parts, "; ")
}

// Add records the first message for field and returns the map so callers can
// start from a nil ValidationErrors value.
func (e ValidationErrors) Add(field, message string) ValidationErrors {
	if e == nil {
		e = ValidationErrors{}
	}
	if field == "" {
		field = "_"
	}
	if _, exists := e[field]; !exists {
		e[field] = message
	}
	return e
}

// Err returns nil when no fields failed, otherwise the map itself.
func (e ValidationErrors) Err() error {
	if len(e) == 0 {
		return nil
	}
	return e
}

// DecodeJSON reads a bounded request body and decodes it with Potato's
// strictjson rules: unknown fields, duplicate keys, trailing data and invalid
// UTF-8 are rejected. The returned error is a *BindError with status 400 or 413.
func DecodeJSON[T any](r *http.Request, maxBytes int64) (T, error) {
	var zero T
	data, err := readBoundBody(r, maxBytes, true)
	if err != nil {
		return zero, err
	}
	if err := requireJSONContentType(r); err != nil {
		return zero, err
	}
	var v T
	if err := strictjson.Decode(data, &v); err != nil {
		return zero, &BindError{Status: http.StatusBadRequest, Code: codeBadJSON, Message: msgBadJSON, err: err}
	}
	return v, nil
}

// ParseForm reads a bounded application/x-www-form-urlencoded body and returns
// the posted values. Query parameters are not mixed into the result.
func ParseForm(r *http.Request, maxBytes int64) (url.Values, error) {
	if _, err := readBoundBody(r, maxBytes, false); err != nil {
		return nil, err
	}
	if err := requireFormContentType(r); err != nil {
		return nil, err
	}
	if err := r.ParseForm(); err != nil {
		return nil, formParseError(err)
	}
	if r.PostForm == nil {
		return url.Values{}, nil
	}
	return cloneValues(r.PostForm), nil
}

// FormString returns the first posted value for key, or empty.
func FormString(form url.Values, key string) string {
	if form == nil {
		return ""
	}
	return form.Get(key)
}

// FormInt parses the first posted value for key as a base-10 integer.
func FormInt(form url.Values, key string) (int, error) {
	raw := strings.TrimSpace(FormString(form, key))
	if raw == "" {
		return 0, fmt.Errorf("missing form field %s", key)
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid integer form field %s", key)
	}
	return n, nil
}

func readBoundBody(r *http.Request, maxBytes int64, jsonBody bool) ([]byte, error) {
	code, msg := codeBadForm, msgBadForm
	if jsonBody {
		code, msg = codeBadJSON, msgBadJSON
	}
	if r == nil {
		return nil, &BindError{Status: http.StatusBadRequest, Code: code, Message: msg, err: errors.New("nil request")}
	}
	if maxBytes <= 0 {
		return nil, &BindError{Status: http.StatusBadRequest, Code: code, Message: msg, err: errors.New("invalid body bound")}
	}
	if r.ContentLength > maxBytes {
		return nil, &BindError{Status: http.StatusRequestEntityTooLarge, Code: codeBodyTooLarge, Message: msgBodyTooLarge}
	}
	if r.Body == nil {
		return []byte{}, nil
	}
	limited := http.MaxBytesReader(nil, r.Body, maxBytes)
	data, err := io.ReadAll(limited)
	r.Body = io.NopCloser(bytes.NewReader(data))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, &BindError{Status: http.StatusRequestEntityTooLarge, Code: codeBodyTooLarge, Message: msgBodyTooLarge, err: err}
		}
		return nil, &BindError{Status: http.StatusBadRequest, Code: code, Message: msg, err: err}
	}
	return data, nil
}

func requireJSONContentType(r *http.Request) error {
	ct := strings.TrimSpace(r.Header.Get("Content-Type"))
	if ct == "" {
		return nil
	}
	media, _, err := mime.ParseMediaType(ct)
	if err != nil || media != "application/json" {
		return &BindError{Status: http.StatusBadRequest, Code: codeBadJSON, Message: msgBadJSON, err: errors.New("content type must be application/json")}
	}
	return nil
}

func requireFormContentType(r *http.Request) error {
	ct := strings.TrimSpace(r.Header.Get("Content-Type"))
	if ct == "" {
		return nil
	}
	media, _, err := mime.ParseMediaType(ct)
	if err != nil || media != "application/x-www-form-urlencoded" {
		return &BindError{Status: http.StatusBadRequest, Code: codeBadForm, Message: msgBadForm, err: errors.New("content type must be application/x-www-form-urlencoded")}
	}
	return nil
}

func formParseError(err error) error {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return &BindError{Status: http.StatusRequestEntityTooLarge, Code: codeBodyTooLarge, Message: msgBodyTooLarge, err: err}
	}
	return &BindError{Status: http.StatusBadRequest, Code: codeBadForm, Message: msgBadForm, err: err}
}

func cloneValues(in url.Values) url.Values {
	out := make(url.Values, len(in))
	for k, vs := range in {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

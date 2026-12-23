package potato

import (
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

const (
	codeBadRequest          = "bad_request"
	codeUnprocessableEntity = "unprocessable_entity"
	codeNotFound            = "not_found"
	codeInternalError       = "internal_error"
	msgInternalError        = "Internal Server Error"
)

// HTTPError is a client-safe HTTP failure. Fields is used for 422 responses.
type HTTPError struct {
	Status  int               `json:"status"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *HTTPError) Error() string {
	if e == nil {
		return msgInternalError
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Status > 0 {
		return http.StatusText(e.Status)
	}
	return msgInternalError
}

// BadRequest returns a 400 error with a client-safe message.
func BadRequest(message string) *HTTPError {
	if message == "" {
		message = http.StatusText(http.StatusBadRequest)
	}
	return &HTTPError{Status: http.StatusBadRequest, Code: codeBadRequest, Message: message}
}

// UnprocessableEntity returns a 422 error with optional field messages.
func UnprocessableEntity(message string, fields map[string]string) *HTTPError {
	if message == "" {
		message = http.StatusText(http.StatusUnprocessableEntity)
	}
	return &HTTPError{Status: http.StatusUnprocessableEntity, Code: codeUnprocessableEntity, Message: message, Fields: cloneFields(fields)}
}

// NotFound returns a 404 error with a client-safe message.
func NotFound(message string) *HTTPError {
	if message == "" {
		message = http.StatusText(http.StatusNotFound)
	}
	return &HTTPError{Status: http.StatusNotFound, Code: codeNotFound, Message: message}
}

// InternalError returns a generic 500 error that never carries caller details.
func InternalError() *HTTPError {
	return &HTTPError{Status: http.StatusInternalServerError, Code: codeInternalError, Message: msgInternalError}
}

// WriteError writes err as JSON or escaped HTML according to Accept.
// Responses are no-store. Status 5xx never includes internal error details.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	he := normalizeError(err)
	if he.Status >= 500 {
		he = InternalError()
		if errStatus := statusOf(err); errStatus >= 500 {
			he.Status = errStatus
			he.Message = http.StatusText(errStatus)
			if he.Message == "" {
				he.Message = msgInternalError
			}
		}
	}
	if he.Status < 400 {
		he.Status = http.StatusInternalServerError
		he = InternalError()
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Add("Vary", "Accept")
	if prefersJSON(r) {
		writeJSONError(w, r, he)
		return
	}
	writeHTMLError(w, r, he)
}

func normalizeError(err error) *HTTPError {
	if err == nil {
		return InternalError()
	}
	var he *HTTPError
	if errors.As(err, &he) && he != nil {
		out := *he
		out.Fields = cloneFields(he.Fields)
		if out.Status == 0 {
			out.Status = http.StatusInternalServerError
		}
		if out.Code == "" {
			out.Code = codeForStatus(out.Status)
		}
		if out.Message == "" {
			out.Message = http.StatusText(out.Status)
		}
		return &out
	}
	var ve ValidationErrors
	if errors.As(err, &ve) && len(ve) > 0 {
		return UnprocessableEntity(http.StatusText(http.StatusUnprocessableEntity), ve)
	}
	var be *BindError
	if errors.As(err, &be) && be != nil {
		return &HTTPError{Status: be.Status, Code: be.Code, Message: be.Message}
	}
	return InternalError()
}

func statusOf(err error) int {
	var he *HTTPError
	if errors.As(err, &he) && he != nil && he.Status >= 500 {
		return he.Status
	}
	return http.StatusInternalServerError
}

func codeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return codeBadRequest
	case http.StatusNotFound:
		return codeNotFound
	case http.StatusRequestEntityTooLarge:
		return codeBodyTooLarge
	case http.StatusUnprocessableEntity:
		return codeUnprocessableEntity
	default:
		if status >= 500 {
			return codeInternalError
		}
		return "error"
	}
}

func prefersJSON(r *http.Request) bool {
	if r == nil {
		return false
	}
	accept := r.Header.Get("Accept")
	if strings.TrimSpace(accept) == "" {
		return false
	}
	jsonQ, htmlQ := -1.0, -1.0
	for _, part := range strings.Split(accept, ",") {
		media, q := parseAcceptPart(part)
		switch media {
		case "application/json", "application/*":
			if q > jsonQ {
				jsonQ = q
			}
		case "text/html", "text/*":
			if q > htmlQ {
				htmlQ = q
			}
		}
	}
	if jsonQ <= 0 {
		return false
	}
	if htmlQ < 0 {
		return true
	}
	return jsonQ > htmlQ
}

func parseAcceptPart(part string) (string, float64) {
	part = strings.TrimSpace(part)
	if part == "" {
		return "", 0
	}
	media := part
	q := 1.0
	if i := strings.IndexByte(part, ';'); i >= 0 {
		media = strings.TrimSpace(part[:i])
		for _, param := range strings.Split(part[i+1:], ";") {
			param = strings.TrimSpace(param)
			if len(param) >= 2 && (param[0] == 'q' || param[0] == 'Q') && param[1] == '=' {
				if parsed, err := strconv.ParseFloat(strings.TrimSpace(param[2:]), 64); err == nil {
					q = parsed
				}
			}
		}
	}
	return strings.ToLower(media), q
}

func writeJSONError(w http.ResponseWriter, r *http.Request, he *HTTPError) {
	body, err := json.Marshal(he)
	if err != nil {
		he = InternalError()
		body, _ = json.Marshal(he)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(he.Status)
	if r != nil && r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}

func writeHTMLError(w http.ResponseWriter, r *http.Request, he *HTTPError) {
	var b strings.Builder
	title := html.EscapeString(strconv.Itoa(he.Status) + " " + http.StatusText(he.Status))
	b.WriteString("<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>")
	b.WriteString(title)
	b.WriteString("</title></head><body><h1>")
	b.WriteString(title)
	b.WriteString("</h1><p>")
	b.WriteString(html.EscapeString(he.Message))
	b.WriteString("</p>")
	if len(he.Fields) > 0 {
		keys := make([]string, 0, len(he.Fields))
		for k := range he.Fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteString("<ul>")
		for _, k := range keys {
			b.WriteString("<li>")
			b.WriteString(html.EscapeString(k))
			b.WriteString(": ")
			b.WriteString(html.EscapeString(he.Fields[k]))
			b.WriteString("</li>")
		}
		b.WriteString("</ul>")
	}
	b.WriteString("</body></html>")
	body := b.String()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(he.Status)
	if r != nil && r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(body))
}

func cloneFields(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

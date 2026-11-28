// Package delivery resolves bounded presentation and content-encoding variants.
package delivery

import (
	"net/http"
	"strconv"
	"strings"
)

type Profile string

const (
	Terminal    Profile = "terminal"
	Lightweight Profile = "lightweight"
	Enhanced    Profile = "enhanced"
)

func Profiles() []Profile { return []Profile{Terminal, Lightweight, Enhanced} }

type Scores struct {
	Terminal, Lightweight, Enhanced int
}

type Decision struct {
	Profile  Profile
	Score    int // Heuristic, not a calibrated probability.
	Explicit bool
	Scores   Scores
}

// Negotiate scores independent request-local signals. Unknown clients get the
// lightweight baseline. UA identification is advisory, not a security boundary.
func Negotiate(r *http.Request) Decision {
	ua := strings.ToLower(r.UserAgent())
	scores := Scores{Terminal: 5, Lightweight: 60, Enhanced: 30}
	for _, name := range []string{"lynx/", "w3m/", "links (", "elinks/", "links/", "curl/", "wget/"} {
		if strings.Contains(ua, name) {
			scores.Terminal = 98
			break
		}
	}
	if strings.Contains(ua, "mozilla/") && (strings.Contains(ua, "chrome/") ||
		strings.Contains(ua, "firefox/") || strings.Contains(ua, "safari/")) {
		scores.Enhanced += 30
	}
	// Optional advisory hint; do not solicit fingerprinting signals.
	hint := strings.ToLower(strings.Trim(strings.TrimSpace(r.Header.Get("Sec-CH-Prefers-Reduced-Data")), "\""))
	if hint == "no-preference" {
		scores.Enhanced += 25
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Save-Data")), "on") || hint == "reduce" {
		scores.Lightweight += 35
	}
	// All profiles share the same native HTML core. An explicit preference is
	// safe even if a UA heuristic suggested a different profile.
	switch p := Profile(r.URL.Query().Get("view")); p {
	case Terminal:
		scores.Terminal = 100
		return Decision{p, 100, true, scores}
	case Lightweight:
		scores.Lightweight = 100
		return Decision{p, 100, true, scores}
	case Enhanced:
		scores.Enhanced = 100
		return Decision{p, 100, true, scores}
	}
	// Ties favor lightweight. Terminal recognition outweighs advisory hints.
	d := Decision{Lightweight, scores.Lightweight, false, scores}
	if scores.Terminal > d.Score {
		d.Profile, d.Score = Terminal, scores.Terminal
	}
	if scores.Enhanced > d.Score {
		d.Profile, d.Score = Enhanced, scores.Enhanced
	}
	return d
}

type Encoding string

const (
	Identity Encoding = "identity"
	Gzip     Encoding = "gzip"
	Brotli   Encoding = "br"
)

// EncodingFor honors explicit exclusions and wildcard precedence. Identity
// is acceptable by default unless explicitly excluded (including *;q=0).
// Missing Accept-Encoding deliberately selects identity.
func EncodingFor(h http.Header, gzipAvailable, preferGzip bool) (Encoding, bool) {
	order := []Encoding{Identity}
	if gzipAvailable {
		if preferGzip {
			order = []Encoding{Gzip, Identity}
		} else {
			order = append(order, Gzip)
		}
	}
	return SelectEncoding(h, order)
}

// SelectEncoding takes available encodings in preference order (e.g. by size).
// Highest client quality wins; server preference only breaks ties.
func SelectEncoding(h http.Header, order []Encoding) (Encoding, bool) {
	values := h.Values("Accept-Encoding")
	if len(values) == 0 {
		return Identity, true
	}
	q := map[string]int{}
	for _, item := range strings.Split(strings.Join(values, ","), ",") {
		parts := strings.Split(item, ";")
		name := strings.ToLower(strings.TrimSpace(parts[0]))
		if name != "*" && name != "gzip" && name != "identity" && name != "br" {
			continue
		}
		quality := 1000
		if len(parts) > 1 {
			if len(parts) != 2 {
				quality = 0
			} else {
				k, v, ok := strings.Cut(strings.TrimSpace(parts[1]), "=")
				if !ok || !strings.EqualFold(k, "q") {
					quality = 0
				} else {
					quality = parseQuality(v)
				}
			}
		}
		// Conflicting duplicates are treated conservatively.
		if old, exists := q[name]; !exists || quality < old {
			q[name] = quality
		}
	}
	best := Encoding("")
	quality := 0
	for _, enc := range order {
		v, explicit := q[string(enc)]
		if !explicit {
			if enc == Identity {
				v = 1000
				if star, ok := q["*"]; ok && star == 0 {
					v = 0
				}
			} else {
				v = q["*"]
			}
		}
		if v > quality {
			best, quality = enc, v
		}
	}
	return best, quality > 0
}

func parseQuality(s string) int {
	// RFC qvalue grammar: 0 or 1, optional dot and at most 3 digits.
	if len(s) == 0 || len(s) > 5 || (s[0] != '0' && s[0] != '1') {
		return 0
	}
	if len(s) == 1 {
		if s == "1" {
			return 1000
		}
		return 0
	}
	if s[1] != '.' {
		return 0
	}
	n := 0
	for _, c := range s[2:] {
		if c < '0' || c > '9' || (s[0] == '1' && c != '0') {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	if s[0] == '1' {
		return 1000
	}
	for i := len(s) - 2; i < 3; i++ {
		n *= 10
	}
	return n
}

// Length is shared by encoded and identity responses.
func Length(n int) string { return strconv.Itoa(n) }

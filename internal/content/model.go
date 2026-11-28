// Package content defines immutable compiled content and publication policy.
// It deliberately has no Markdown or build-tool dependencies.
package content

import (
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Status string

const (
	Draft     Status = "draft"
	Preview   Status = "preview"
	Scheduled Status = "scheduled"
	Published Status = "published"
	Unlisted  Status = "unlisted"
	Archived  Status = "archived"
	Expired   Status = "expired"
)

type Window struct {
	PublishAt *time.Time `json:"publishAt,omitempty"`
	ExpireAt  *time.Time `json:"expireAt,omitempty"`
}

type Variant struct {
	HTML   []byte `json:"html"`
	Gzip   []byte `json:"gzip"`
	Brotli []byte `json:"brotli"`
}

type Media struct {
	Data   []byte `json:"data"`
	Type   string `json:"type"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type Entry struct {
	ID          string             `json:"id"`
	Locale      string             `json:"locale"`
	Title       string             `json:"title"`
	Description string             `json:"description,omitempty"`
	Author      string             `json:"author,omitempty"`
	Status      Status             `json:"status"`
	Window      Window             `json:"window"`
	Indexable   bool               `json:"indexable"`
	Media       map[string]Media   `json:"media,omitempty"`
	Variants    map[string]Variant `json:"variants"`
}

func (e Entry) Visible(now time.Time) bool {
	switch e.Status {
	case Published, Scheduled, Unlisted:
	default:
		return false
	}
	return (e.Window.PublishAt == nil || !now.Before(*e.Window.PublishAt)) &&
		(e.Window.ExpireAt == nil || now.Before(*e.Window.ExpireAt))
}

func (e Entry) Listed(now time.Time) bool     { return e.Status != Unlisted && e.Visible(now) }
func (e Entry) Searchable(now time.Time) bool { return e.Indexable && e.Listed(now) }
func (e Entry) URL() string                   { return "/" + e.Locale + "/blog/" + e.ID }

type Bundle struct {
	Version    int `json:"version"`
	positions  map[string]int
	titleIndex map[string]map[string][]int
	Entries    []Entry `json:"entries"`
	// The index is internal. All result selection still applies publication policy.
	Index map[string]map[string][]int `json:"index"`
}

const BundleVersion = 6

func (b *Bundle) prepare() {
	b.positions = make(map[string]int, len(b.Entries))
	for i := range b.Entries {
		b.positions[b.Entries[i].URL()] = i
	}
}
func (b *Bundle) entryPosition(e *Entry) int {
	if i, ok := b.positions[e.URL()]; ok && &b.Entries[i] == e {
		return i
	}
	return -1
}
func (b *Bundle) Find(locale, id string, now time.Time) (*Entry, bool) {
	if b.positions != nil {
		if i, ok := b.positions["/"+locale+"/blog/"+id]; ok && b.Entries[i].Visible(now) {
			return &b.Entries[i], true
		}
		return nil, false
	}
	for i := range b.Entries {
		e := &b.Entries[i]
		if e.Locale == locale && e.ID == id && e.Visible(now) {
			return e, true
		}
	}
	return nil, false
}

type Summary struct {
	Title, URL string
	PublishAt  *time.Time
}

func (b *Bundle) List(locale string, now time.Time) []Summary {
	var out []Summary
	for _, e := range b.Entries {
		if e.Locale == locale && e.Listed(now) {
			out = append(out, Summary{e.Title, e.URL(), e.Window.PublishAt})
		}
	}
	return out
}

// TokensFor uses the same locale-aware normalization at build and query time.
var fold = cases.Fold()

func Tokens(s string) []string { return TokensFor("en", s) }
func TokensFor(locale, s string) []string {
	s = norm.NFC.String(fold.String(norm.NFC.String(s)))
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= '০' && r <= '৯':
			return '0' + r - '০'
		case r >= '٠' && r <= '٩':
			return '0' + r - '٠'
		case r >= '۰' && r <= '۹':
			return '0' + r - '۰'
		}
		if locale == "ar" && (r == 0x0640 || ((r >= 0x0610 && r <= 0x061a) || (r >= 0x064b && r <= 0x065f) || r == 0x0670 || (r >= 0x06d6 && r <= 0x06ed)) && unicode.IsMark(r)) {
			return -1
		}
		return r
	}, s)
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) })
}

const MaxQueryBytes = 256
const MaxQueryTerms = 12
const MaxSearchResults = 50

// PrepareSearch derives title postings once, before a validated bundle is
// shared with handlers. It changes no serialized data or publication policy.
func (b *Bundle) PrepareSearch() {
	index := make(map[string]map[string][]int)
	for i, e := range b.Entries {
		if !e.Indexable || e.Status == Unlisted {
			continue
		}
		if index[e.Locale] == nil {
			index[e.Locale] = make(map[string][]int)
		}
		seen := map[string]bool{}
		for _, term := range TokensFor(e.Locale, e.Title) {
			if !seen[term] {
				index[e.Locale][term] = append(index[e.Locale][term], i)
				seen[term] = true
			}
		}
	}
	b.titleIndex = index
}
func hasPosting(postings []int, i int) bool {
	at := sort.SearchInts(postings, i)
	return at < len(postings) && postings[at] == i
}
func (b *Bundle) Search(locale, query string, now time.Time) []Summary {
	if len(query) > MaxQueryBytes || !utf8.ValidString(query) {
		return nil
	}
	terms := TokensFor(locale, query)
	if len(terms) == 0 || len(terms) > MaxQueryTerms {
		return nil
	}
	// Intersect the shortest sorted posting list with the others. Deduplicate
	// query terms and retain AND matching; never rank unpublished content.
	var postings [MaxQueryTerms][]int
	var titlePostings [MaxQueryTerms][]int
	seen := make(map[string]bool, len(terms))
	count, maxScore := 0, 0
	shortest := 0
	for _, term := range terms {
		if seen[term] {
			continue
		}
		seen[term] = true
		p := b.Index[locale][term]
		if len(p) == 0 {
			return nil
		}
		postings[count] = p
		titlePostings[count] = b.titleIndex[locale][term]
		if len(titlePostings[count]) > 0 {
			maxScore++
		}
		if count == 0 || len(p) < len(postings[shortest]) {
			shortest = count
		}
		count++
	}
	if b.titleIndex == nil {
		maxScore = count
	}
	// Rank by distinct normalized query terms present in the title, then
	// original canonical entry order. Bounded buckets avoid sorting an
	// arbitrarily large candidate set or retaining request-dependent scores.
	var buckets [MaxQueryTerms + 1][MaxSearchResults]int
	var sizes [MaxQueryTerms + 1]int
	for _, i := range postings[shortest] {
		if i < 0 || i >= len(b.Entries) {
			continue
		}
		e := &b.Entries[i]
		if e.Locale != locale || !e.Searchable(now) {
			continue
		}
		match := true
		for j := 0; j < count; j++ {
			if j != shortest && !hasPosting(postings[j], i) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		score := 0
		if b.titleIndex != nil {
			for j := 0; j < count; j++ {
				if hasPosting(titlePostings[j], i) {
					score++
				}
			}
		} else {
			// Useful for compiler/test bundles that have not been prepared yet.
			distinct := map[string]bool{}
			for _, term := range TokensFor(locale, e.Title) {
				if seen[term] && !distinct[term] {
					score++
					distinct[term] = true
				}
			}
		}
		if sizes[score] < MaxSearchResults {
			buckets[score][sizes[score]] = i
			sizes[score]++
		}
		if sizes[maxScore] == MaxSearchResults {
			break
		}
	}
	var out []Summary
	for score := maxScore; score >= 0; score-- {
		for _, i := range buckets[score][:sizes[score]] {
			e := &b.Entries[i]
			out = append(out, Summary{e.Title, e.URL(), e.Window.PublishAt})
			if len(out) == MaxSearchResults {
				return out
			}
		}
	}
	return out
}

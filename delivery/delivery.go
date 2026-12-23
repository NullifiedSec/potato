// Package delivery resolves bounded presentation and content-encoding variants.
package delivery

import (
	"net/http"

	internal "github.com/NullifiedSec/potato/internal/delivery"
)

type Profile = internal.Profile
type Scores = internal.Scores
type Decision = internal.Decision
type Encoding = internal.Encoding

const (
	Terminal    = internal.Terminal
	Lightweight = internal.Lightweight
	Enhanced    = internal.Enhanced
	Identity    = internal.Identity
	Gzip        = internal.Gzip
	Brotli      = internal.Brotli
)

func Profiles() []Profile { return internal.Profiles() }

func Negotiate(r *http.Request) Decision { return internal.Negotiate(r) }

func EncodingFor(h http.Header, gzipAvailable, preferGzip bool) (Encoding, bool) {
	return internal.EncodingFor(h, gzipAvailable, preferGzip)
}

func SelectEncoding(h http.Header, order []Encoding) (Encoding, bool) {
	return internal.SelectEncoding(h, order)
}

func Length(n int) string { return internal.Length(n) }

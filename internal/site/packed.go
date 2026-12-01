package site

import (
	"io"
	"log/slog"
	"net/http"
	"sort"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/hotcache"
)

func servePacked(logger *slog.Logger, w http.ResponseWriter, r *http.Request, p *content.Packed, cache *hotcache.Cache, span content.Span, kind string) {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Length", delivery.Length(int(span.Size)))
	if r.Method == http.MethodHead {
		w.WriteHeader(200)
		return
	}
	if cache != nil {
		data, err := cache.Get(r.Context(), span, func() io.Reader { return p.Reader(span) })
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			logger.Error("packed cache read failed")
			panic(http.ErrAbortHandler)
		}
		if data != nil {
			_, _ = w.Write(data)
			return
		}
	}
	// Fixed-size chunks, no whole representation allocation. Cancellation is
	// checked between chunks; a partial failed response is never retried.
	reader := p.Reader(span)
	var buf [8192]byte
	remaining := span.Size
	for remaining > 0 {
		if r.Context().Err() != nil {
			return
		}
		n, err := reader.Read(buf[:])
		if n > 0 {
			written, writeErr := w.Write(buf[:n])
			if writeErr != nil || written != n {
				return
			}
			remaining -= int64(n)
		}
		if err != nil && !(err == io.EOF && remaining == 0) || n == 0 && remaining > 0 {
			logger.Error("packed read failed")
			panic(http.ErrAbortHandler)
		}
	}
}
func packedEncoding(r *http.Request, spans [3]content.Span) (delivery.Encoding, content.Span, bool) {
	order := [3]int{0, 1, 2}
	sort.SliceStable(order[:], func(i, j int) bool { return spans[order[i]].Size < spans[order[j]].Size })
	encs := [3]delivery.Encoding{delivery.Identity, delivery.Gzip, delivery.Brotli}
	choices := [3]delivery.Encoding{encs[order[0]], encs[order[1]], encs[order[2]]}
	e, ok := delivery.SelectEncoding(r.Header, choices[:])
	for i, v := range encs {
		if v == e {
			return e, spans[i], ok
		}
	}
	return e, content.Span{}, false
}

package potato

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/NullifiedSec/potato/delivery"
	"github.com/andybalholm/brotli"
)

const defaultCompressMinBytes = 1024

// CompressConfig controls response compression. Zero values select defaults:
// MinBytes 1024, gzip.DefaultCompression, Brotli quality 6, and the built-in
// compressible media-type set. Brotli is available because this module already
// depends on github.com/andybalholm/brotli.
type CompressConfig struct {
	// MinBytes is the smallest body that will be compressed. Zero uses 1024.
	// A negative value compresses any non-empty body.
	MinBytes int
	// Level is the gzip compression level. Zero uses gzip.DefaultCompression.
	Level int
	// BrotliLevel is the Brotli quality. Zero uses quality 6. Negative disables
	// Brotli so only gzip is negotiated.
	BrotliLevel int
	// ContentTypes lists compressible media types without parameters. Empty
	// uses the default set (text/*, JSON, XML, JavaScript, SVG, WASM, and
	// +json/+xml suffixes).
	ContentTypes []string
}

// Compress returns middleware that compresses eligible responses with gzip
// or Brotli according to Accept-Encoding quality values. Equal qualities
// prefer Brotli.
func Compress() Middleware {
	return CompressWithConfig(CompressConfig{})
}

// CompressWithConfig returns compression middleware using cfg.
func CompressWithConfig(cfg CompressConfig) Middleware {
	c := newCompressor(cfg)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			addAcceptEncodingVary(w.Header())
			if r.Method == http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			cw := c.wrap(w, r)
			defer cw.finish()
			next.ServeHTTP(cw, r)
		})
	}
}

type compressor struct {
	minBytes     int
	gzipLevel    int
	brotliLevel  int
	enableBrotli bool
	types        map[string]struct{}
	defaultTypes bool
	order        []delivery.Encoding
	gzipPool     sync.Pool
	brotliPool   sync.Pool
}

func newCompressor(cfg CompressConfig) *compressor {
	c := &compressor{
		minBytes:     cfg.MinBytes,
		gzipLevel:    cfg.Level,
		brotliLevel:  cfg.BrotliLevel,
		enableBrotli: cfg.BrotliLevel >= 0,
		defaultTypes: len(cfg.ContentTypes) == 0,
	}
	if c.minBytes == 0 {
		c.minBytes = defaultCompressMinBytes
	}
	if c.minBytes < 0 {
		c.minBytes = 0
	}
	if c.gzipLevel == 0 {
		c.gzipLevel = gzip.DefaultCompression
	}
	if _, err := gzip.NewWriterLevel(io.Discard, c.gzipLevel); err != nil {
		c.gzipLevel = gzip.DefaultCompression
	}
	if c.brotliLevel == 0 {
		c.brotliLevel = brotli.DefaultCompression
	}
	if c.brotliLevel < brotli.BestSpeed || c.brotliLevel > brotli.BestCompression {
		if cfg.BrotliLevel >= 0 {
			c.brotliLevel = brotli.DefaultCompression
		}
	}
	if c.defaultTypes {
		c.types = defaultCompressTypes()
	} else {
		c.types = make(map[string]struct{}, len(cfg.ContentTypes))
		for _, item := range cfg.ContentTypes {
			media := mediaType(item)
			if media != "" {
				c.types[media] = struct{}{}
			}
		}
	}
	c.order = []delivery.Encoding{delivery.Gzip, delivery.Identity}
	if c.enableBrotli {
		c.order = []delivery.Encoding{delivery.Brotli, delivery.Gzip, delivery.Identity}
	}
	c.gzipPool.New = func() any {
		w, err := gzip.NewWriterLevel(io.Discard, c.gzipLevel)
		if err != nil {
			w = gzip.NewWriter(io.Discard)
		}
		return w
	}
	if c.enableBrotli {
		level := c.brotliLevel
		c.brotliPool.New = func() any {
			return brotli.NewWriterLevel(io.Discard, level)
		}
	}
	return c
}

func defaultCompressTypes() map[string]struct{} {
	types := []string{
		"text/html",
		"text/css",
		"text/plain",
		"text/javascript",
		"text/xml",
		"text/csv",
		"text/markdown",
		"application/javascript",
		"application/json",
		"application/xml",
		"application/xhtml+xml",
		"application/ld+json",
		"application/manifest+json",
		"application/wasm",
		"application/rss+xml",
		"application/atom+xml",
		"image/svg+xml",
	}
	out := make(map[string]struct{}, len(types))
	for _, item := range types {
		out[item] = struct{}{}
	}
	return out
}

func (c *compressor) wrap(w http.ResponseWriter, r *http.Request) *compressWriter {
	return &compressWriter{ResponseWriter: w, compressor: c, req: r, status: http.StatusOK}
}

func (c *compressor) compressible(contentType string) bool {
	media := mediaType(contentType)
	if media == "" {
		return false
	}
	if _, ok := c.types[media]; ok {
		return true
	}
	if !c.defaultTypes {
		return false
	}
	if strings.HasPrefix(media, "text/") && media != "text/event-stream" {
		return true
	}
	return strings.HasSuffix(media, "+json") || strings.HasSuffix(media, "+xml")
}

func (c *compressor) negotiate(h http.Header) string {
	enc, ok := delivery.SelectEncoding(h, c.order)
	if !ok || enc == delivery.Identity {
		return ""
	}
	return string(enc)
}

type compressWriter struct {
	http.ResponseWriter
	compressor *compressor
	req        *http.Request

	status      int
	wroteHeader bool
	committed   bool
	finished    bool
	skip        bool
	decided     bool
	encoding    string
	buf         bytes.Buffer
	encoder     io.Writer
	closeEnc    func() error
	flushEnc    func() error
	release     func()
}

func (w *compressWriter) WriteHeader(code int) {
	if code < 200 && code != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.status = code
	if code == http.StatusSwitchingProtocols || skipCompressStatus(code) {
		w.skip = true
		w.decided = true
		w.commitIdentity()
	}
}

func (w *compressWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.skip {
		w.commitIdentity()
		return w.ResponseWriter.Write(p)
	}
	if w.decided {
		return w.writeDecided(p)
	}
	if _, err := w.buf.Write(p); err != nil {
		return 0, err
	}
	if w.shouldDecideNow() {
		if err := w.decide(false); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (w *compressWriter) shouldDecideNow() bool {
	if n, ok := contentLength(w.Header()); ok {
		if n < w.compressor.minBytes || w.buf.Len() >= n {
			return true
		}
	}
	return w.buf.Len() >= w.compressor.minBytes
}

func (w *compressWriter) writeDecided(p []byte) (int, error) {
	if w.encoder != nil {
		return w.encoder.Write(p)
	}
	w.commitIdentity()
	return w.ResponseWriter.Write(p)
}

func (w *compressWriter) Flush() {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if !w.decided && !w.skip {
		// Explicit Flush before MinBytes commits an identity response.
		_ = w.decide(true)
	}
	if w.flushEnc != nil {
		_ = w.flushEnc()
	}
	if !w.committed {
		if w.encoding != "" {
			w.commitCompressed()
		} else {
			w.commitIdentity()
		}
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *compressWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *compressWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.finish()
	hj, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return hj.Hijack()
}

func (w *compressWriter) finish() {
	if w.finished {
		return
	}
	w.finished = true
	if w.wroteHeader && !w.decided && !w.skip {
		_ = w.decide(false)
	}
	if w.closeEnc != nil {
		err := w.closeEnc()
		w.closeEnc = nil
		if err != nil && w.release != nil {
			w.release = nil
		}
	}
	if w.release != nil {
		w.release()
		w.release = nil
	}
	if w.wroteHeader && !w.committed {
		if w.encoding != "" {
			w.commitCompressed()
		} else {
			w.commitIdentity()
		}
	}
	if !w.decided && w.buf.Len() > 0 {
		w.commitIdentity()
		_, _ = w.ResponseWriter.Write(w.buf.Bytes())
		w.buf.Reset()
	}
}

func (w *compressWriter) decide(forceIdentity bool) error {
	if w.decided {
		return nil
	}
	w.decided = true
	if w.skip || (forceIdentity && w.buf.Len() < w.compressor.minBytes) {
		return w.flushIdentityBuffer()
	}
	if w.buf.Len() == 0 {
		w.skip = true
		return nil
	}
	if n, ok := contentLength(w.Header()); ok && n < w.compressor.minBytes {
		return w.flushIdentityBuffer()
	}
	if w.buf.Len() < w.compressor.minBytes {
		return w.flushIdentityBuffer()
	}
	if !w.eligible() {
		return w.flushIdentityBuffer()
	}
	encoding := w.compressor.negotiate(w.req.Header)
	if encoding == "" {
		return w.flushIdentityBuffer()
	}
	if err := w.startEncoder(encoding); err != nil {
		w.encoding = ""
		return w.flushIdentityBuffer()
	}
	w.encoding = encoding
	w.commitCompressed()
	_, err := w.encoder.Write(w.buf.Bytes())
	w.buf.Reset()
	return err
}

func (w *compressWriter) eligible() bool {
	h := w.Header()
	if enc := strings.TrimSpace(h.Get("Content-Encoding")); enc != "" && !strings.EqualFold(enc, "identity") {
		return false
	}
	if hasNoTransform(h) {
		return false
	}
	if w.req.Header.Get("Range") != "" {
		return false
	}
	ct := h.Get("Content-Type")
	if ct == "" && w.buf.Len() > 0 {
		ct = http.DetectContentType(w.buf.Bytes())
		h.Set("Content-Type", ct)
	}
	return w.compressor.compressible(ct)
}

func (w *compressWriter) startEncoder(encoding string) error {
	switch encoding {
	case string(delivery.Gzip):
		gz := w.compressor.gzipPool.Get().(*gzip.Writer)
		gz.Reset(w.ResponseWriter)
		w.encoder = gz
		w.flushEnc = gz.Flush
		w.closeEnc = gz.Close
		w.release = func() {
			gz.Reset(io.Discard)
			w.compressor.gzipPool.Put(gz)
		}
		return nil
	case string(delivery.Brotli):
		if !w.compressor.enableBrotli {
			return io.ErrUnexpectedEOF
		}
		br := w.compressor.brotliPool.Get().(*brotli.Writer)
		br.Reset(w.ResponseWriter)
		w.encoder = br
		w.flushEnc = br.Flush
		w.closeEnc = br.Close
		w.release = func() {
			br.Reset(io.Discard)
			w.compressor.brotliPool.Put(br)
		}
		return nil
	default:
		return io.ErrUnexpectedEOF
	}
}

func (w *compressWriter) flushIdentityBuffer() error {
	w.encoding = ""
	w.skip = true
	w.commitIdentity()
	if w.buf.Len() == 0 {
		return nil
	}
	_, err := w.ResponseWriter.Write(w.buf.Bytes())
	w.buf.Reset()
	return err
}

func (w *compressWriter) commitIdentity() {
	if w.committed {
		return
	}
	w.committed = true
	addAcceptEncodingVary(w.Header())
	w.ResponseWriter.WriteHeader(w.status)
}

func (w *compressWriter) commitCompressed() {
	if w.committed {
		return
	}
	h := w.Header()
	h.Del("Content-Length")
	weakenETag(h)
	h.Set("Content-Encoding", w.encoding)
	addAcceptEncodingVary(h)
	w.committed = true
	w.ResponseWriter.WriteHeader(w.status)
}

func skipCompressStatus(code int) bool {
	return code == http.StatusNoContent || code == http.StatusResetContent || code == http.StatusNotModified
}

func contentLength(h http.Header) (int, bool) {
	raw := strings.TrimSpace(h.Get("Content-Length"))
	if raw == "" {
		return 0, false
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func mediaType(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	media, _, err := mime.ParseMediaType(v)
	if err != nil {
		media, _, _ = strings.Cut(v, ";")
		media = strings.TrimSpace(media)
	}
	return strings.ToLower(media)
}

func addAcceptEncodingVary(h http.Header) {
	for _, value := range h.Values("Vary") {
		for _, part := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "Accept-Encoding") {
				return
			}
		}
	}
	h.Add("Vary", "Accept-Encoding")
}

func hasNoTransform(h http.Header) bool {
	for _, value := range h.Values("Cache-Control") {
		for _, part := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "no-transform") {
				return true
			}
		}
	}
	return false
}

func weakenETag(h http.Header) {
	etag := strings.TrimSpace(h.Get("ETag"))
	if etag == "" || strings.HasPrefix(etag, "W/") || strings.HasPrefix(etag, "w/") {
		return
	}
	h.Set("ETag", "W/"+etag)
}

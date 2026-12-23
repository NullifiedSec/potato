package assets

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

const (
	// DefaultPrefix is the URL prefix used when WithPrefix is omitted.
	DefaultPrefix = "/assets/"
	// HashLength is the hex prefix of the SHA-256 digest placed in URLs.
	HashLength = 16

	defaultMaxFileBytes  int64 = 32 << 20
	defaultMaxTotalBytes int64 = 256 << 20
	defaultMaxFiles            = 8192

	immutableCache = "public, max-age=31536000, immutable"
	unhashedCache  = "no-store"
)

// Option configures Bundle construction.
type Option func(*settings) error

type settings struct {
	prefix        string
	gzip          bool
	unhashed      bool
	cacheControl  string
	subDir        string
	maxFileBytes  int64
	maxTotalBytes int64
	maxFiles      int
}

// Asset is the public identity of one fingerprinted file.
type Asset struct {
	Path        string
	URL         string
	Hash        string
	ContentType string
	Size        int
}

// Bundle is an immutable set of fingerprinted files loaded at construction.
type Bundle struct {
	prefix       string
	unhashed     bool
	cacheControl string
	byPath       map[string]*file
	byURL        map[string]*file
	logical      map[string]*file
}

type file struct {
	asset       Asset
	fingerName  string
	identity    []byte
	gzip        []byte
	identityTag string
	gzipTag     string
}

// WithPrefix sets the URL prefix. The default is "/assets/". The prefix
// must be an absolute path without ".", "..", or null bytes.
func WithPrefix(prefix string) Option {
	return func(s *settings) error {
		normalized, err := normalizePrefix(prefix)
		if err != nil {
			return err
		}
		s.prefix = normalized
		return nil
	}
}

// WithGzip precompresses compressible files in memory. Handler then serves
// gzip bytes when the client accepts gzip and the compressed body is smaller.
func WithGzip() Option {
	return func(s *settings) error {
		s.gzip = true
		return nil
	}
}

// WithUnhashed serves logical paths such as "/assets/app.css" in addition
// to fingerprinted URLs. Unhashed responses use Cache-Control: no-store
// unless WithCacheControl sets an explicit override.
func WithUnhashed() Option {
	return func(s *settings) error {
		s.unhashed = true
		return nil
	}
}

// WithCacheControl overrides the Cache-Control header written for
// fingerprinted responses. An empty value keeps the default
// "public, max-age=31536000, immutable". Unhashed aliases stay
// "no-store" unless this option sets a non-empty value, in which case
// that value is written for both fingerprinted and unhashed responses.
// WithCacheControl("no-store") therefore guarantees no-store on both.
// Values containing CR or LF are rejected during New.
func WithCacheControl(value string) Option {
	return func(s *settings) error {
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("invalid cache-control")
		}
		s.cacheControl = value
		return nil
	}
}

// WithSubDir applies fs.Sub(fsys, dir) inside New so an embed.FS of
// "assets/*.css" can be passed without a manual Sub. Empty dir and "."
// are no-ops. Invalid, missing, or traversal paths return an error.
func WithSubDir(dir string) Option {
	return func(s *settings) error {
		normalized, err := normalizeSubDir(dir)
		if err != nil {
			return err
		}
		s.subDir = normalized
		return nil
	}
}

// WithMaxFileBytes bounds one source file. The default is 32 MiB.
func WithMaxFileBytes(n int64) Option {
	return func(s *settings) error {
		if n <= 0 {
			return fmt.Errorf("max file bytes must be positive")
		}
		s.maxFileBytes = n
		return nil
	}
}

// New walks fsys, fingerprints every regular file, and returns a Bundle.
func New(fsys fs.FS, opts ...Option) (*Bundle, error) {
	if fsys == nil {
		return nil, fmt.Errorf("nil filesystem")
	}
	cfg := settings{
		prefix:        DefaultPrefix,
		maxFileBytes:  defaultMaxFileBytes,
		maxTotalBytes: defaultMaxTotalBytes,
		maxFiles:      defaultMaxFiles,
	}
	for _, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("nil option")
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	if cfg.subDir != "" {
		sub, err := openSubDir(fsys, cfg.subDir)
		if err != nil {
			return nil, err
		}
		fsys = sub
	}

	b := &Bundle{
		prefix:       cfg.prefix,
		unhashed:     cfg.unhashed,
		cacheControl: cfg.cacheControl,
		byPath:       make(map[string]*file),
		byURL:        make(map[string]*file),
		logical:      make(map[string]*file),
	}
	var total int64
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if err := validLogicalPath(name); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("not a regular file: %s", name)
		}
		if info.Size() > cfg.maxFileBytes {
			return fmt.Errorf("file %s exceeds size limit", name)
		}
		if len(b.byPath) >= cfg.maxFiles {
			return fmt.Errorf("filesystem exceeds file count limit")
		}
		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		if int64(len(body)) > cfg.maxFileBytes {
			return fmt.Errorf("file %s exceeds size limit", name)
		}
		total += int64(len(body))
		if total > cfg.maxTotalBytes {
			return fmt.Errorf("filesystem exceeds total size limit")
		}
		item, err := fingerprint(cfg, name, body)
		if err != nil {
			return err
		}
		if _, exists := b.byURL[item.asset.URL]; exists {
			return fmt.Errorf("fingerprinted URL collision for %s", name)
		}
		logical := logicalURL(cfg.prefix, name)
		if _, exists := b.byURL[logical]; exists {
			return fmt.Errorf("logical path %s collides with a fingerprinted URL", name)
		}
		if _, exists := b.logical[logical]; exists {
			return fmt.Errorf("logical URL collision for %s", name)
		}
		if _, exists := b.logical[item.asset.URL]; exists {
			return fmt.Errorf("fingerprinted URL collision for %s", name)
		}
		b.byPath[name] = item
		b.byURL[item.asset.URL] = item
		b.logical[logical] = item
		return nil
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}

func fingerprint(cfg settings, name string, body []byte) (*file, error) {
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	fingerName := fingerprintedName(name, hash[:HashLength])
	url := logicalURL(cfg.prefix, fingerName)
	ctype := contentType(name, body)
	item := &file{
		asset: Asset{
			Path:        name,
			URL:         url,
			Hash:        hash,
			ContentType: ctype,
			Size:        len(body),
		},
		fingerName:  fingerName,
		identity:    append([]byte(nil), body...),
		identityTag: `"` + hash + `"`,
	}
	if cfg.gzip && compressible(ctype) {
		gz, err := compressGzip(body)
		if err != nil {
			return nil, fmt.Errorf("gzip %s: %w", name, err)
		}
		if len(gz) < len(body) {
			gzSum := sha256.Sum256(gz)
			item.gzip = gz
			item.gzipTag = `"` + hex.EncodeToString(gzSum[:]) + `"`
		}
	}
	return item, nil
}

// URL returns the fingerprinted URL for a logical path, or "" if unknown.
func (b *Bundle) URL(logicalPath string) string {
	item, ok := b.lookup(logicalPath)
	if !ok {
		return ""
	}
	return item.asset.URL
}

// Lookup returns the fingerprinted asset for a logical path.
func (b *Bundle) Lookup(logicalPath string) (Asset, bool) {
	item, ok := b.lookup(logicalPath)
	if !ok {
		return Asset{}, false
	}
	return item.asset, true
}

// Hash returns the full SHA-256 hex digest of a logical path.
func (b *Bundle) Hash(logicalPath string) (string, bool) {
	item, ok := b.lookup(logicalPath)
	if !ok {
		return "", false
	}
	return item.asset.Hash, true
}

func (b *Bundle) lookup(logicalPath string) (*file, bool) {
	if b == nil {
		return nil, false
	}
	name := strings.TrimPrefix(logicalPath, "/")
	item, ok := b.byPath[name]
	return item, ok
}

// Handler serves registered fingerprinted assets. It is safe for concurrent use.
func (b *Bundle) Handler() http.Handler {
	return http.HandlerFunc(b.serve)
}

func (b *Bundle) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	item, cache, ok := b.resolve(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	body := item.identity
	etag := item.identityTag
	encoded := false
	if len(item.gzip) > 0 {
		w.Header().Add("Vary", "Accept-Encoding")
		switch negotiateGzip(r.Header) {
		case encodingGzip:
			body = item.gzip
			etag = item.gzipTag
			encoded = true
		case encodingNone:
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
	}
	h := w.Header()
	h.Set("Content-Type", item.asset.ContentType)
	h.Set("Cache-Control", cache)
	h.Set("ETag", etag)
	h.Set("X-Content-Type-Options", "nosniff")
	if encoded {
		h.Set("Content-Encoding", "gzip")
	}
	req := r
	if r.Header.Get("Range") != "" || r.Header.Get("If-Range") != "" {
		req = r.Clone(r.Context())
		req.Header.Del("Range")
		req.Header.Del("If-Range")
	}
	http.ServeContent(w, req, item.fingerName, time.Time{}, bytes.NewReader(body))
}

func (b *Bundle) resolve(r *http.Request) (*file, string, bool) {
	if b == nil {
		return nil, "", false
	}
	p := r.URL.Path
	if p == "" || strings.ContainsRune(p, 0) || r.URL.RawPath != "" {
		return nil, "", false
	}
	if !strings.HasPrefix(p, "/") || path.Clean(p) != p || strings.Contains(p, "..") || strings.Contains(p, "\\") {
		return nil, "", false
	}
	if item, ok := b.byURL[p]; ok {
		return item, b.fingerprintedCache(), true
	}
	if b.unhashed {
		if item, ok := b.logical[p]; ok {
			return item, b.unhashedCache(), true
		}
	}
	return nil, "", false
}

func (b *Bundle) fingerprintedCache() string {
	if b != nil && b.cacheControl != "" {
		return b.cacheControl
	}
	return immutableCache
}

func (b *Bundle) unhashedCache() string {
	if b != nil && b.cacheControl != "" {
		return b.cacheControl
	}
	return unhashedCache
}

type encodingChoice int

const (
	encodingIdentity encodingChoice = iota
	encodingGzip
	encodingNone
)

func negotiateGzip(h http.Header) encodingChoice {
	values := h.Values("Accept-Encoding")
	if len(values) == 0 {
		return encodingIdentity
	}
	gzipQ, starQ, identityQ := -1, -1, -1
	for _, item := range strings.Split(strings.Join(values, ","), ",") {
		name, q, ok := parseEncoding(item)
		if !ok {
			continue
		}
		switch name {
		case "gzip":
			if gzipQ < 0 || q < gzipQ {
				gzipQ = q
			}
		case "identity":
			if identityQ < 0 || q < identityQ {
				identityQ = q
			}
		case "*":
			if starQ < 0 || q < starQ {
				starQ = q
			}
		}
	}
	gzipAccept := encodingQuality(gzipQ, starQ, false)
	identityAccept := encodingQuality(identityQ, starQ, true)
	if gzipAccept <= 0 && identityAccept <= 0 {
		return encodingNone
	}
	if gzipAccept > 0 && gzipAccept >= identityAccept {
		return encodingGzip
	}
	return encodingIdentity
}

func encodingQuality(explicit, star int, identity bool) int {
	if explicit >= 0 {
		return explicit
	}
	if star >= 0 {
		return star
	}
	if identity {
		return 1000
	}
	return 0
}

func parseEncoding(item string) (string, int, bool) {
	parts := strings.Split(item, ";")
	name := strings.ToLower(strings.TrimSpace(parts[0]))
	if name == "" {
		return "", 0, false
	}
	quality := 1000
	if len(parts) > 1 {
		if len(parts) != 2 {
			return name, 0, true
		}
		k, v, ok := strings.Cut(strings.TrimSpace(parts[1]), "=")
		if !ok || !strings.EqualFold(k, "q") {
			return name, 0, true
		}
		quality = parseQuality(v)
	}
	return name, quality, true
}

func parseQuality(s string) int {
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

func compressGzip(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	w, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err = w.Write(data); err != nil {
		_ = w.Close()
		return nil, err
	}
	if err = w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func contentType(name string, body []byte) string {
	if ctype := mime.TypeByExtension(path.Ext(name)); ctype != "" {
		return ctype
	}
	return http.DetectContentType(body)
}

func compressible(ctype string) bool {
	media, _, _ := mime.ParseMediaType(ctype)
	if media == "" {
		media = ctype
	}
	switch {
	case strings.HasPrefix(media, "text/"):
		return true
	case media == "application/javascript", media == "text/javascript",
		media == "application/json", media == "application/xml",
		media == "image/svg+xml", media == "application/wasm",
		media == "application/manifest+json":
		return true
	default:
		return false
	}
}

func fingerprintedName(logical, short string) string {
	dir, base := path.Split(logical)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" {
		return dir + base + "." + short
	}
	return dir + stem + "." + short + ext
}

func logicalURL(prefix, name string) string {
	if prefix == "/" {
		return "/" + name
	}
	return prefix + name
}

func normalizePrefix(prefix string) (string, error) {
	if prefix == "" {
		return "", fmt.Errorf("empty prefix")
	}
	if strings.ContainsRune(prefix, 0) || strings.Contains(prefix, "\\") {
		return "", fmt.Errorf("invalid prefix")
	}
	if !strings.HasPrefix(prefix, "/") {
		return "", fmt.Errorf("prefix must be an absolute path")
	}
	if prefix != "/" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	cleaned := path.Clean(prefix)
	if prefix != "/" {
		if cleaned == "/" {
			return "", fmt.Errorf("noncanonical prefix")
		}
		cleaned += "/"
	}
	if cleaned != prefix || strings.Contains(prefix, "..") {
		return "", fmt.Errorf("noncanonical prefix")
	}
	return prefix, nil
}

func normalizeSubDir(dir string) (string, error) {
	if dir == "" || dir == "." {
		return "", nil
	}
	if strings.ContainsRune(dir, 0) || strings.Contains(dir, "\\") || !fs.ValidPath(dir) {
		return "", fmt.Errorf("invalid subdir %q", dir)
	}
	return dir, nil
}

func openSubDir(fsys fs.FS, dir string) (fs.FS, error) {
	info, err := fs.Stat(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("missing subdir %q", dir)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("subdir %q is not a directory", dir)
	}
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("invalid subdir %q", dir)
	}
	return sub, nil
}

func validLogicalPath(name string) error {
	if name == "" || strings.ContainsRune(name, 0) || strings.Contains(name, "\\") {
		return fmt.Errorf("invalid asset path %q", name)
	}
	if strings.HasPrefix(name, "/") || path.Clean(name) != name || strings.Contains(name, "..") {
		return fmt.Errorf("invalid asset path %q", name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("invalid asset path %q", name)
		}
	}
	return nil
}

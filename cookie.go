package potato

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
)

const (
	minCookieKeyBytes   = 32
	defaultCookieMaxLen = 4096
)

var (
	// ErrCookieNotFound is returned when the named cookie is absent.
	ErrCookieNotFound = errors.New("cookie not found")
	// ErrCookieInvalid is returned when a cookie is malformed or fails HMAC verification.
	ErrCookieInvalid = errors.New("cookie invalid")
	// ErrCookieTooLarge is returned when a cookie value exceeds the codec bound.
	ErrCookieTooLarge = errors.New("cookie too large")
)

// CookieOptions overrides signed-cookie attributes. Zero values keep the
// secure defaults: Path "/", HttpOnly, and SameSite Lax.
type CookieOptions struct {
	Path     string
	Domain   string
	MaxAge   int
	Expires  time.Time
	Secure   bool
	SameSite http.SameSite
}

// CookieCodec signs and verifies HttpOnly cookies with HMAC-SHA256.
// The codec is immutable after construction and safe for concurrent use.
type CookieCodec struct {
	primary  []byte
	previous [][]byte
	maxLen   int
}

// NewCookieCodec copies the primary signing key and any previous rotation keys.
// Each key must be at least 32 bytes.
func NewCookieCodec(primary []byte, previous ...[]byte) (*CookieCodec, error) {
	if len(primary) < minCookieKeyBytes {
		return nil, errors.New("signing key must be at least 32 bytes")
	}
	c := &CookieCodec{
		primary: append([]byte(nil), primary...),
		maxLen:  defaultCookieMaxLen,
	}
	for _, key := range previous {
		if len(key) < minCookieKeyBytes {
			return nil, errors.New("previous signing key must be at least 32 bytes")
		}
		c.previous = append(c.previous, append([]byte(nil), key...))
	}
	return c, nil
}

// SetSigned writes a signed HttpOnly cookie. Oversized or invalid names are not written.
func (c *CookieCodec) SetSigned(w http.ResponseWriter, name, value string, opts CookieOptions) {
	if c == nil || w == nil || !validCookieName(name) {
		return
	}
	encoded, err := c.encode(name, value)
	if err != nil {
		return
	}
	http.SetCookie(w, c.cookie(name, encoded, opts))
}

// ReadSigned returns the verified cookie value or a sentinel error.
func (c *CookieCodec) ReadSigned(r *http.Request, name string) (string, error) {
	if c == nil || r == nil || !validCookieName(name) {
		return "", ErrCookieInvalid
	}
	ck, err := r.Cookie(name)
	if err != nil {
		if errors.Is(err, http.ErrNoCookie) {
			return "", ErrCookieNotFound
		}
		return "", ErrCookieInvalid
	}
	if len(ck.Value) > c.maxLen {
		return "", ErrCookieTooLarge
	}
	return c.decode(name, ck.Value)
}

func (c *CookieCodec) encode(name, value string) (string, error) {
	payload := base64.RawURLEncoding.EncodeToString([]byte(value))
	mac := base64.RawURLEncoding.EncodeToString(c.mac(c.primary, name, payload))
	encoded := payload + "." + mac
	if len(encoded) > c.maxLen {
		return "", ErrCookieTooLarge
	}
	return encoded, nil
}

func (c *CookieCodec) decode(name, encoded string) (string, error) {
	payload, sig, ok := strings.Cut(encoded, ".")
	if !ok || sig == "" || strings.Contains(sig, ".") {
		return "", ErrCookieInvalid
	}
	want, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || len(want) != sha256.Size {
		return "", ErrCookieInvalid
	}
	if !c.verify(name, payload, want) {
		return "", ErrCookieInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return "", ErrCookieInvalid
	}
	return string(raw), nil
}

func (c *CookieCodec) verify(name, payload string, want []byte) bool {
	ok := hmac.Equal(want, c.mac(c.primary, name, payload))
	for _, key := range c.previous {
		if hmac.Equal(want, c.mac(key, name, payload)) {
			ok = true
		}
	}
	return ok
}

func (c *CookieCodec) mac(key []byte, name, payload string) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write([]byte(name))
	_, _ = m.Write([]byte{0})
	_, _ = m.Write([]byte(payload))
	return m.Sum(nil)
}

func (c *CookieCodec) cookie(name, value string, opts CookieOptions) *http.Cookie {
	path := opts.Path
	if path == "" {
		path = "/"
	}
	sameSite := opts.SameSite
	if sameSite == 0 {
		sameSite = http.SameSiteLaxMode
	}
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		Domain:   opts.Domain,
		MaxAge:   opts.MaxAge,
		Expires:  opts.Expires,
		Secure:   opts.Secure,
		HttpOnly: true,
		SameSite: sameSite,
	}
}

func validCookieName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c <= 0x20 || c >= 0x7f || c == '=' || c == ';' || c == ',' {
			return false
		}
	}
	return true
}

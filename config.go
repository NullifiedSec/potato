package potato

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"

	"github.com/NullifiedSec/potato/internal/routing"
	"github.com/NullifiedSec/potato/strictjson"
)

const defaultListen = "127.0.0.1:8080"

// Config is the public server configuration. Unknown JSON fields are rejected.
type Config struct {
	Listen       string `json:"listen"`
	PublicOrigin string `json:"publicOrigin,omitempty"`
	MaxBodyBytes int64  `json:"maxBodyBytes,omitempty"`
}

// DefaultConfig listens on loopback and bounds mutating bodies at 64 KiB.
func DefaultConfig() Config {
	return Config{Listen: defaultListen, MaxBodyBytes: routing.DefaultMaxBodyBytes}
}

// LoadConfig reads a strict JSON config file. An empty path returns defaults.
func LoadConfig(path string) (Config, error) {
	if path == "" {
		return DefaultConfig(), nil
	}
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	defer f.Close()
	return DecodeConfig(f)
}

// DecodeConfig parses a bounded strict JSON document into Config.
func DecodeConfig(r io.Reader) (Config, error) {
	const maxConfigBytes = 64 << 10
	data, err := io.ReadAll(io.LimitReader(r, maxConfigBytes+1))
	if err != nil {
		return Config{}, err
	}
	if len(data) > maxConfigBytes {
		return Config{}, fmt.Errorf("config exceeds size limit")
	}
	cfg := DefaultConfig()
	if len(bytes.TrimSpace(data)) == 0 {
		return cfg, cfg.Validate()
	}
	if err := strictjson.Decode(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}
	if cfg.Listen == "" {
		cfg.Listen = defaultListen
	}
	if cfg.MaxBodyBytes == 0 {
		cfg.MaxBodyBytes = routing.DefaultMaxBodyBytes
	}
	return cfg, cfg.Validate()
}

// Validate checks listen address, optional public origin and body bound.
func (c Config) Validate() error {
	_, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return fmt.Errorf("listen must be host:port: %w", err)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("listen port must be between 0 and 65535")
	}
	if c.MaxBodyBytes < 0 || c.MaxBodyBytes > routing.MaxBodyBytes {
		return fmt.Errorf("maxBodyBytes must be 1..%d", routing.MaxBodyBytes)
	}
	return validateOrigin(c.PublicOrigin)
}

var dnsName = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

func validateOrigin(origin string) error {
	if origin == "" {
		return nil
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || u.Host != u.Hostname() || len(u.Host) > 253 || !dnsName.MatchString(u.Host) || net.ParseIP(u.Host) != nil || origin != "https://"+u.Host {
		return fmt.Errorf("publicOrigin must be a bare lowercase HTTPS DNS origin without port or trailing slash")
	}
	return nil
}

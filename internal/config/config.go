// Package config loads strict, typed server configuration.
package config

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"net"
	"net/url"
	"github.com/NullifiedSec/potato/internal/strictjson"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
)

//go:embed default.json
var defaults []byte

type Config struct {
	DiagnosticsDir string `json:"diagnosticsDir,omitempty"`
	LiveReload     bool   `json:"liveReload,omitempty"`
	PackedCacheMiB int    `json:"packedCacheMiB,omitempty"`
	AdaptiveMode   bool   `json:"adaptiveMode,omitempty"`
	PackedContent  bool   `json:"packedContent,omitempty"`
	SurvivalMode   bool   `json:"survivalMode,omitempty"`
	ScalarBundle   string `json:"scalarBundle,omitempty"`
	ScalarSHA256   string `json:"scalarSHA256,omitempty"`
	APIEnabled     bool   `json:"apiEnabled,omitempty"`
	Listen         string `json:"listen"`
	PublicOrigin   string `json:"publicOrigin,omitempty"`
	ContentPackage string `json:"contentPackage,omitempty"`
	ContentSHA256  string `json:"contentSHA256,omitempty"`
}

// Load reads the embedded default or an explicitly selected local JSON file.
func Load(path string) (Config, error) {
	if path == "" {
		return Decode(bytes.NewReader(defaults))
	}
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	defer f.Close()
	return Decode(f)
}

func Decode(r io.Reader) (Config, error) {
	var cfg Config
	const maxConfigBytes = 64 << 10
	data, err := io.ReadAll(io.LimitReader(r, maxConfigBytes+1))
	if err != nil {
		return Config{}, err
	}
	if len(data) > maxConfigBytes {
		return Config{}, fmt.Errorf("config exceeds size limit")
	}
	if err := strictjson.Decode(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}

	_, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return Config{}, fmt.Errorf("listen must be host:port: %w", err)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return Config{}, fmt.Errorf("listen port must be between 1 and 65535")
	}
	if err := ValidateOrigin(cfg.PublicOrigin); err != nil {
		return Config{}, err
	}
	if err := ValidatePackage(cfg); err != nil {
		return Config{}, err
	}
	if err := ValidateScalar(cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}
func ValidatePackage(cfg Config) error {
	if cfg.DiagnosticsDir != "" && (runtime.GOOS != "linux" || !filepath.IsAbs(cfg.DiagnosticsDir) || filepath.Clean(cfg.DiagnosticsDir) != cfg.DiagnosticsDir || cfg.SurvivalMode) {
		return fmt.Errorf("diagnosticsDir requires Linux, clean absolute path, and no survival mode")
	}
	if cfg.LiveReload && (runtime.GOOS != "linux" || !cfg.PackedContent || cfg.SurvivalMode || cfg.ScalarBundle != "" || cfg.ScalarSHA256 != "") {
		return fmt.Errorf("liveReload requires Linux packed content, without survival mode or Scalar")
	}
	if cfg.PackedCacheMiB < 0 || cfg.PackedCacheMiB > 64 || cfg.PackedCacheMiB > 0 && (!cfg.PackedContent || !cfg.AdaptiveMode || cfg.SurvivalMode) {
		return fmt.Errorf("packedCacheMiB must be 0..64 and requires adaptive packed content")
	}
	if cfg.PackedContent && cfg.ContentPackage == "" {
		return fmt.Errorf("packedContent requires contentPackage")
	}
	if cfg.SurvivalMode && cfg.AdaptiveMode {
		return fmt.Errorf("survivalMode and adaptiveMode are mutually exclusive")
	}
	if (cfg.SurvivalMode || cfg.AdaptiveMode) && cfg.ScalarBundle != "" {
		return fmt.Errorf("survival/adaptive mode does not support Scalar")
	}
	if cfg.ContentPackage == "" && cfg.ContentSHA256 == "" {
		return nil
	}
	if !filepath.IsAbs(cfg.ContentPackage) || !packageDigest.MatchString(cfg.ContentSHA256) {
		return fmt.Errorf("contentPackage requires an absolute path and contentSHA256 requires a lowercase SHA-256 digest")
	}
	return nil
}
func ValidateScalar(cfg Config) error {
	if cfg.ScalarBundle == "" && cfg.ScalarSHA256 == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(cfg.Listen)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsLoopback() || !cfg.APIEnabled || cfg.PublicOrigin != "" || !filepath.IsAbs(cfg.ScalarBundle) || !packageDigest.MatchString(cfg.ScalarSHA256) {
		return fmt.Errorf("Scalar requires apiEnabled, numeric loopback listen, no publicOrigin, absolute scalarBundle and scalarSHA256")
	}
	return nil
}

var packageDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

var dnsName = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

// Empty disables public discovery. A configured origin is a bare canonical HTTPS DNS origin.
func ValidateOrigin(origin string) error {
	if origin == "" {
		return nil
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || u.Host != u.Hostname() || len(u.Host) > 253 || !dnsName.MatchString(u.Host) || net.ParseIP(u.Host) != nil || origin != "https://"+u.Host {
		return fmt.Errorf("publicOrigin must be a bare lowercase HTTPS DNS origin without port or trailing slash")
	}
	return nil
}

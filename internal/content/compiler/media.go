package compiler

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/NullifiedSec/potato/internal/content"
)

const maxImageBytes = 8 << 20
const maxImagePixels = 12_000_000
const maxEntryAssets = 32
const maxEntryAssetBytes = 32 << 20

var mediaName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,119}\.(png|jpg|jpeg)$`)

type mediaResolver struct {
	responsive       bool
	candidates       map[string][]imageCandidate
	base, locale, id string
	assets           map[string]content.Media
	byName           map[string]string
	total            int
}

func (m *mediaResolver) resolve(dest string) (string, content.Media, error) {
	var empty content.Media
	if !strings.HasPrefix(dest, "assets/") {
		return "", empty, fmt.Errorf("image must reference a local assets/ file: %q", dest)
	}
	name := strings.TrimPrefix(dest, "assets/")
	if !mediaName.MatchString(name) {
		return "", empty, fmt.Errorf("unsupported image name: %q", name)
	}
	if key, ok := m.byName[name]; ok {
		return key, m.assets[key], nil
	}
	if len(m.assets) >= maxEntryAssets {
		return "", empty, fmt.Errorf("too many images")
	}
	dir := filepath.Join(m.base, "assets")
	info, err := os.Lstat(dir)
	if err != nil {
		return "", empty, err
	}
	if !info.IsDir() {
		return "", empty, fmt.Errorf("assets must be a real directory")
	}
	path := filepath.Join(dir, name)
	info, err = os.Lstat(path)
	if err != nil {
		return "", empty, err
	}
	if !info.Mode().IsRegular() {
		return "", empty, fmt.Errorf("image must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", empty, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxImageBytes+1))
	if err != nil {
		return "", empty, err
	}
	if len(raw) > maxImageBytes {
		return "", empty, fmt.Errorf("image too large")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return "", empty, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return "", empty, fmt.Errorf("image dimensions exceed budget")
	}
	ext := filepath.Ext(name)
	if (format == "png" && ext != ".png") || (format == "jpeg" && ext != ".jpg" && ext != ".jpeg") || (format != "png" && format != "jpeg") {
		return "", empty, fmt.Errorf("image format does not match extension")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", empty, err
	}
	raw, mime, err := encodeImage(img, format)
	if err != nil {
		return "", empty, err
	}
	asset := content.Media{Data: raw, Type: mime, Width: cfg.Width, Height: cfg.Height}
	if m.responsive {
		if key := m.duplicate(asset); key != "" {
			m.byName[name] = key
			return key, m.assets[key], nil
		}
	}
	if len(raw) > maxImageBytes || m.total+len(raw) > maxEntryAssetBytes {
		return "", empty, fmt.Errorf("optimized images exceed budget")
	}
	key := mediaKey(name, asset)
	m.assets[key] = asset
	m.byName[name] = key
	m.total += len(raw)
	if m.responsive {
		if err = m.responsiveCandidates(key, asset, img, format); err != nil {
			return "", empty, err
		}
	}
	return key, asset, nil
}
func mediaKey(name string, asset content.Media) string {
	return fmt.Sprintf("%x/%s", sha256.Sum256(asset.Data), name)
}
func encodeImage(img image.Image, format string) ([]byte, string, error) {
	var b bytes.Buffer
	mime := "image/png"
	var err error
	if format == "png" {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, img)
	} else {
		mime = "image/jpeg"
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: 82})
	}
	return b.Bytes(), mime, err
}

func (m *mediaResolver) url(key string) string {
	return "/" + m.locale + "/blog/" + m.id + "/assets/" + key
}

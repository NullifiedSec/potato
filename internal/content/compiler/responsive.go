package compiler

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"sort"
	"strings"

	"github.com/NullifiedSec/potato/internal/content"
)

type imageCandidate struct {
	key   string
	width int
}

// Box-average premultiplied samples: deterministic, bounded and alpha-safe.
// Only downscaling is supported. No production transform or new dependency.
func downscale(src image.Image, width int) *image.NRGBA {
	b := src.Bounds()
	height := max(1, (b.Dy()*width+b.Dx()/2)/b.Dx())
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			x0, x1 := x*b.Dx()/width, (x+1)*b.Dx()/width
			y0, y1 := y*b.Dy()/height, (y+1)*b.Dy()/height
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					rr, gg, bb, aa := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					r += uint64(rr)
					g += uint64(gg)
					bl += uint64(bb)
					a += uint64(aa)
					n++
				}
			}
			if a > 0 {
				dst.SetNRGBA(x, y, color.NRGBA{uint8((r*255 + a/2) / a), uint8((g*255 + a/2) / a), uint8((bl*255 + a/2) / a), uint8((a*255 + n*65535/2) / (n * 65535))})
			}
		}
	}
	return dst
}
func (m *mediaResolver) responsiveCandidates(key string, asset content.Media, img image.Image, format string) error {
	if m.candidates == nil {
		m.candidates = map[string][]imageCandidate{}
	}
	var rows []imageCandidate
	for _, w := range []int{480, 960} {
		if w >= asset.Width {
			continue
		}
		resized := downscale(img, w)
		raw, mime, err := encodeImage(resized, format)
		if err != nil {
			return err
		}
		if len(raw) >= len(asset.Data) || len(raw) > maxImageBytes {
			continue
		}
		ext := filepath.Ext(key)
		name := fmt.Sprintf("responsive-%d%s", w, ext)
		candidate := content.Media{Data: raw, Type: mime, Width: w, Height: resized.Bounds().Dy()}
		k := mediaKey(name, candidate)
		if _, ok := m.assets[k]; !ok {
			if len(m.assets) >= maxEntryAssets || m.total+len(raw) > maxEntryAssetBytes {
				continue
			}
			m.assets[k] = candidate
			m.total += len(raw)
		}
		rows = append(rows, imageCandidate{k, w})
	}
	if len(rows) > 0 {
		rows = append(rows, imageCandidate{key, asset.Width})
		m.candidates[key] = rows
	}
	return nil
}

// Reuse identical encoded bytes within a translation without changing
// publication ownership or sharing a public URL across entries.
func (m *mediaResolver) duplicate(asset content.Media) string {
	prefix := strings.SplitN(mediaKey("image", asset), "/", 2)[0] + "/"
	var keys []string
	for k, v := range m.assets {
		if strings.HasPrefix(k, prefix) && v.Type == asset.Type && v.Width == asset.Width && v.Height == asset.Height {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		return keys[0]
	}
	return ""
}

// Package buildcompress is used only by the developer tool and its tests.
package buildcompress

import (
	"bytes"
	"compress/gzip"

	"github.com/andybalholm/brotli"
)

func Encode(data []byte) (gz, br []byte, err error) {
	var g, b bytes.Buffer
	z, err := gzip.NewWriterLevel(&g, gzip.BestCompression)
	if err != nil {
		return nil, nil, err
	}
	if _, err = z.Write(data); err != nil {
		return nil, nil, err
	}
	if err = z.Close(); err != nil {
		return nil, nil, err
	}
	// Quality 11 is worthwhile for small pages, but the high-quality
	// encoder's allocation churn dominates large article compilation.
	// Keep small representations byte-compatible with prior releases.
	quality := 11
	if len(data) >= 64<<10 {
		quality = 6
	}
	w := brotli.NewWriterLevel(&b, quality)
	if _, err = w.Write(data); err != nil {
		return nil, nil, err
	}
	if err = w.Close(); err != nil {
		return nil, nil, err
	}
	return g.Bytes(), b.Bytes(), nil
}

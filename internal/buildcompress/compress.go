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
	w := brotli.NewWriterLevel(&b, 11)
	if _, err = w.Write(data); err != nil {
		return nil, nil, err
	}
	if err = w.Close(); err != nil {
		return nil, nil, err
	}
	return g.Bytes(), b.Bytes(), nil
}

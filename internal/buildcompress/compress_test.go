package buildcompress

import (
	"bytes"
	"compress/gzip"
	"github.com/andybalholm/brotli"
	"io"
	"testing"
)

func TestEncodeDeterministic(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("বাংলা <p>Potato</p>"), bytes.Repeat([]byte("HTML and CSS"), 1000)} {
		gz, br, err := Encode(data)
		if err != nil {
			t.Fatal(err)
		}
		gz2, br2, err := Encode(data)
		if err != nil || !bytes.Equal(gz, gz2) || !bytes.Equal(br, br2) {
			t.Fatal("nondeterministic compressed data")
		}
		z, err := gzip.NewReader(bytes.NewReader(gz))
		if err != nil {
			t.Fatal(err)
		}
		out, err := io.ReadAll(z)
		_ = z.Close()
		if err != nil || !bytes.Equal(data, out) {
			t.Fatal("gzip mismatch")
		}
		out, err = io.ReadAll(brotli.NewReader(bytes.NewReader(br)))
		if err != nil || !bytes.Equal(data, out) {
			t.Fatal("brotli mismatch")
		}
	}
}

func TestLargeRepresentationCompression(t *testing.T) {
	for _, size := range []int{(64 << 10) - 1, 64 << 10, 96 << 10} {
		data := bytes.Repeat([]byte("Potato native documentation and article content. "), size/16+1)[:size]
		_, compressed, err := Encode(data)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := io.ReadAll(brotli.NewReader(bytes.NewReader(compressed)))
		if err != nil || !bytes.Equal(decoded, data) {
			t.Fatal("large representation round trip", err)
		}
		quality := 11
		if size >= 64<<10 {
			quality = 6
		}
		var expected bytes.Buffer
		w := brotli.NewWriterLevel(&expected, quality)
		if _, err = w.Write(data); err != nil {
			t.Fatal(err)
		}
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(compressed, expected.Bytes()) {
			t.Fatal("unexpected quality at boundary", size)
		}
	}
}

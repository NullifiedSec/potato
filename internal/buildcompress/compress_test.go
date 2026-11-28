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

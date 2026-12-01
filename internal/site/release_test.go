package site

import (
	"bytes"
	"compress/gzip"
	"io"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/site/assets"
	"github.com/NullifiedSec/potato/internal/site/catalog"
)

func TestCompiledReleaseRepresentations(t *testing.T) {
	verify := func(t *testing.T, plain, gz, br []byte) {
		t.Helper()
		if len(plain) == 0 || len(gz) == 0 || len(br) == 0 {
			t.Fatal("empty representation")
		}
		z, err := gzip.NewReader(bytes.NewReader(gz))
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := io.ReadAll(io.LimitReader(z, int64(len(plain))+1))
		closeErr := z.Close()
		if err != nil || closeErr != nil || !bytes.Equal(decoded, plain) {
			t.Fatal("gzip mismatch", err, closeErr)
		}
		decoded, err = io.ReadAll(io.LimitReader(brotli.NewReader(bytes.NewReader(br)), int64(len(plain))+1))
		if err != nil || !bytes.Equal(decoded, plain) {
			t.Fatal("brotli mismatch", err)
		}
	}
	b := compiledContent()
	if err := content.NewPackage(*b).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, e := range b.Entries {
		for key, v := range e.Variants {
			t.Run(e.Locale+"/"+e.ID+"/"+key, func(t *testing.T) { verify(t, v.HTML, v.Gzip, v.Brotli) })
		}
	}
	for _, name := range assets.Names() {
		t.Run(name, func(t *testing.T) {
			v := load(name)
			if !bytes.Equal(v.identity, assets.Bytes(name)) {
				t.Fatal("fingerprinted stylesheet differs from source")
			}
			verify(t, v.identity, v.gzip, v.br)
		})
	}
	for _, p := range catalog.Pages() {
		if p.Mode != catalog.SSG {
			continue
		}
		for _, mode := range privacy.Modes() {
			for _, profile := range delivery.Profiles() {
				name := catalog.PrivacyArtifact(p.ID, profile, mode)
				t.Run(name, func(t *testing.T) { v := load(name); verify(t, v.identity, v.gzip, v.br) })
			}
		}
	}
}

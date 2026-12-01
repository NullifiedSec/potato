package main

import (
	"context"
	"github.com/a-h/templ"
	"io"
	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"os"
	"path/filepath"
	"testing"
)

func TestApplicationStaticGeneration(t *testing.T) {
	component := func(p delivery.Profile) templ.Component {
		return templ.ComponentFunc(func(c context.Context, w io.Writer) error {
			_, err := io.WriteString(w, string(p)+":"+string(privacy.FromContext(c)))
			return err
		})
	}
	d := application.Definition{Pages: []application.Page{{ID: "fixture", Pattern: "GET /app/fixture", Mode: application.SSG, Static: component}}, Fragments: map[string]templ.Component{"example": component(delivery.Terminal)}}
	d, err := d.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = generateStatic(dir, d); err != nil {
		t.Fatal(err)
	}
	for _, p := range delivery.Profiles() {
		for _, m := range privacy.Modes() {
			name := application.PrivacyArtifact("fixture", p, m)
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil || string(b) != string(p)+":"+string(m) {
				t.Fatal(name, string(b), err)
			}
			for _, ext := range []string{".gz", ".br"} {
				if info, err := os.Stat(filepath.Join(dir, name+ext)); err != nil || info.Size() == 0 {
					t.Fatal(name+ext, err)
				}
			}
		}
	}
	if _, err = os.Stat(filepath.Join(dir, application.FragmentArtifact("example"))); err != nil {
		t.Fatal(err)
	}
}

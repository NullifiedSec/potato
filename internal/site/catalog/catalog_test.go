package catalog

import (
	"testing"

	"github.com/NullifiedSec/potato/internal/app"
)

func TestValidateCatalog(t *testing.T) {
	definition := app.Definition()
	pages := definition.Pages
	fragments := definition.Fragments
	if err := Validate(pages, fragments); err != nil {
		t.Fatal(err)
	}
	for _, modify := range []func([]Page){
		func(p []Page) { p[0].Static = nil },
		func(p []Page) { p[1].Dynamic = nil },
		func(p []Page) { p[2].Fragment = "missing" },
		func(p []Page) { p[2].ID = p[0].ID },
		func(p []Page) { p[0].ID = "../unsafe" },
		func(p []Page) { p[0].Pattern = p[1].Pattern },
		func(p []Page) { p[0].Mode = "unknown" },
	} {
		p := append([]Page(nil), app.Definition().Pages...)
		modify(p)
		if err := Validate(p, fragments); err == nil {
			t.Fatal("invalid page accepted", p)
		}
	}
}

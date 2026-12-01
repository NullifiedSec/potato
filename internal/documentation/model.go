// Package docsite defines the bounded, embedded documentation catalog.
package docsite

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/NullifiedSec/potato/internal/content"
)

const MaxPages = 64
const MaxBytes = 8 << 20

type Page struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
type Section struct {
	Title string `json:"title"`
	Pages []Page `json:"pages"`
}
type Catalog struct {
	Sections []Section `json:"sections"`
}
type Artifact struct {
	Catalog Catalog         `json:"catalog"`
	Package content.Package `json:"package"`
}

var slug = regexp.MustCompile("^[a-z0-9]+(?:-[a-z0-9]+)*$")

func (c Catalog) Validate() error {
	if len(c.Sections) == 0 || len(c.Sections) > 16 {
		return fmt.Errorf("invalid documentation sections")
	}
	seen := map[string]bool{}
	for _, s := range c.Sections {
		if strings.TrimSpace(s.Title) == "" || len(s.Title) > 100 || len(s.Pages) == 0 {
			return fmt.Errorf("invalid documentation section")
		}
		for _, p := range s.Pages {
			if len(p.ID) > 64 || !slug.MatchString(p.ID) || p.ID == "search" || strings.TrimSpace(p.Title) == "" || len(p.Title) > 160 || seen[p.ID] {
				return fmt.Errorf("invalid or duplicate documentation page %q", p.ID)
			}
			seen[p.ID] = true
			if len(seen) > MaxPages {
				return fmt.Errorf("too many documentation pages")
			}
		}
	}
	return nil
}
func (a *Artifact) Validate() error {
	if err := a.Catalog.Validate(); err != nil {
		return err
	}
	if err := a.Package.Validate(); err != nil {
		return err
	}
	i := 0
	for _, s := range a.Catalog.Sections {
		for _, p := range s.Pages {
			if i >= len(a.Package.Bundle.Entries) {
				return fmt.Errorf("missing documentation page")
			}
			e := a.Package.Bundle.Entries[i]
			if e.ID != p.ID || e.Title != p.Title || e.Locale != "en" || e.Status != content.Published || !e.Indexable || e.Window.PublishAt != nil || e.Window.ExpireAt != nil || len(e.Media) != 0 {
				return fmt.Errorf("invalid documentation entry %q", p.ID)
			}
			i++
		}
	}
	if i != len(a.Package.Bundle.Entries) {
		return fmt.Errorf("unexpected documentation pages")
	}
	return nil
}
func (c Catalog) Neighbors(id string) (previous, next *Page) {
	var pages []Page
	for _, s := range c.Sections {
		pages = append(pages, s.Pages...)
	}
	for i, p := range pages {
		if p.ID == id {
			if i > 0 {
				previous = &pages[i-1]
			}
			if i+1 < len(pages) {
				next = &pages[i+1]
			}
			break
		}
	}
	return
}

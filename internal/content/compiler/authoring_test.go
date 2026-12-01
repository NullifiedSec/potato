package compiler

import (
	"github.com/yuin/goldmark/util"
	"github.com/NullifiedSec/potato/internal/privacy"
	"strings"
	"testing"
)

func TestAuthoring(t *testing.T) {
	source := []byte("## Parent\n\n#### Child\n\n### Sibling\n\n## Next\n\n" +
		"~~~potato-toc\nnested\n~~~\n\n" +
		"See [@paper] twice [@paper] and [[sample|<script>]] or [[ar:another|Arabic]].\n\n" +
		"`[[sample]] [@missing]`\n\n" +
		"~~~potato-references\n" + `[{"id":"paper","title":"Research <example>","author":"Author","year":"2026","url":"https://example.org/paper?a=1&b=2"}]` + "\n~~~\n\n" +
		"~~~potato-quote\n" + `{"text":"Quoted potato","attribution":"<author>"}` + "\n~~~")
	for _, mode := range privacy.Modes() {
		for _, terminal := range []bool{false, true} {
			raw, terms, err := markdownMode(source, "rich", nil, terminal, mode)
			if err != nil {
				t.Fatal(err)
			}
			s := string(raw)
			for _, marker := range []string{
				`<li><a href="#parent">Parent</a><ol><li><a href="#child">Child</a></li><li><a href="#sibling">Sibling</a></li></ol></li><li><a href="#next">Next</a></li>`,
				`href="#potato-ref-paper">[1]</a>`, `id="potato-ref-paper"`, `Research &lt;example&gt;`,
				`href="https://example.org/paper?a=1&amp;b=2"`, `<code>[[sample]] [@missing]</code>`,
				`href="` + privacy.Path(mode, "/en/blog/sample") + `">&lt;script&gt;</a>`,
				`href="` + privacy.Path(mode, "/ar/blog/another") + `">Arabic</a>`, `<figcaption>&lt;author&gt;</figcaption>`,
			} {
				if !strings.Contains(s, marker) {
					t.Fatalf("missing %s in %s", marker, s)
				}
			}
			if strings.Contains(s, "<script>") || strings.Count(s, `href="#potato-ref-paper"`) != 2 || !strings.Contains(strings.Join(terms, " "), "quoted potato") {
				t.Fatal(s, terms)
			}
		}
	}
	for _, dialect := range []string{"commonmark", "gfm", "extended"} {
		raw, _, err := markdown([]byte("[[sample]] [@paper]"), dialect)
		if err != nil || strings.Contains(string(raw), "<a ") {
			t.Fatal(dialect, string(raw), err)
		}
	}
}
func TestAuthoringRejects(t *testing.T) {
	bibliography := "~~~potato-references\n" + `[{"id":"paper","title":"Research"}]` + "\n~~~\n"
	for _, s := range []string{
		"[@missing]", bibliography + "\n" + bibliography,
		"## potato-ref-paper\n\n" + bibliography,
		"~~~potato-references\n" + `[{"id":"paper","title":"X","url":"javascript:alert(1)"}]` + "\n~~~",
		"~~~potato-references\n" + `[{"id":"paper","title":"X"},{"id":"paper","title":"Y"}]` + "\n~~~",
		"~~~potato-quote\n" + `{"text":"X","Text":"Y"}` + "\n~~~",
	} {
		if _, _, err := markdown([]byte(s), "rich"); err == nil {
			t.Fatal("accepted", s)
		}
	}
}
func TestComponentRegistration(t *testing.T) {
	r := componentRegistry{}
	d := typedComponent(func(v quoteBlock) error { return nil }, func(v quoteBlock) string { return v.Text }, func(w util.BufWriter, r richRenderer, v quoteBlock) error { return nil })
	if err := r.register("potato-fixture", d); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"potato-fixture", "potato-toc", "mermaid", "bad"} {
		if err := r.register(name, d); err == nil {
			t.Fatal("accepted", name)
		}
	}
	c, err := r["potato-fixture"](`{"text":"test"}`)
	if err != nil || c.text != "test" {
		t.Fatal(c, err)
	}
}

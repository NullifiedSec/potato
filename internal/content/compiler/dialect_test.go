package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/privacy"
)

func TestDiagramDialects(t *testing.T) {
	dot := "~~~graphviz\ndigraph Pipeline {\nA [label=\"Source <script>\"];\nB [label=\"Compile\"];\nA -> B;\n}\n~~~"
	uml := "~~~plantuml\n@startuml\nparticipant \"Web client\" as C\nparticipant Server\nC -> Server: Request <script>\nServer --> C: Reply\n@enduml\n~~~"
	for _, mode := range privacy.Modes() {
		for _, terminal := range []bool{false, true} {
			raw, terms, err := markdownMode([]byte(dot+"\n\n"+uml), "rich", nil, terminal, mode)
			if err != nil {
				t.Fatal(err)
			}
			out := string(raw)
			for _, marker := range []string{"Source &lt;script&gt; → Compile", "Web client → Server: Request &lt;script&gt;", "Server → Web client: Reply"} {
				if !strings.Contains(out, marker) {
					t.Fatal(marker, out)
				}
			}
			if strings.Contains(out, "<script>") || strings.Contains(out, "<svg ") == terminal || !strings.Contains(strings.Join(terms, " "), "reply") {
				t.Fatal(out, terms)
			}
		}
	}
	for _, s := range []string{
		"~~~dot\ndigraph {\nA [image=\"/etc/passwd\"];\nA -> B;\n}\n~~~",
		"~~~dot\ndigraph {\nA -> A;\n}\n~~~",
		"~~~plantuml\n@startuml\n!include https://example.org/a\nparticipant A\nparticipant B\nA -> B: Hi\n@enduml\n~~~",
		"~~~plantuml\n@startuml\nparticipant A\nparticipant B\nA -> C: Hi\n@enduml\n~~~",
	} {
		if _, _, err := markdown([]byte(s), "rich"); err == nil {
			t.Fatal("accepted", s)
		}
	}
}
func TestDialectProfiles(t *testing.T) {
	source := []byte("Term\n: Definition\n\nNote[^n].\n\n[^n]: Footnote.\n\n| A | B |\n|---|---|\n| 1 | 2 |\n\n~~strike~~\n")
	for _, d := range []string{"extra", "academic"} {
		out, _, err := markdown(source, d)
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{"<dl>", "<table>", "Footnote."} {
			if !strings.Contains(string(out), marker) {
				t.Fatal(d, marker, string(out))
			}
		}
		if strings.Contains(string(out), "<del>") {
			t.Fatal("GFM strikethrough in extra profile")
		}
	}
	math := []byte("Inline \\(x^2\\).")
	for _, d := range []string{"extra", "academic"} {
		out, _, err := markdown(math, d)
		if err != nil || strings.Contains(string(out), "<math ") != (d == "academic") {
			t.Fatal(d, string(out), err)
		}
	}
}
func TestDeclarativeMDX(t *testing.T) {
	src := []byte("## Page\n\n<PotatoQuote text=\"Quoted &amp; &lt;script&gt;\" attribution=\"Writer\" />\n\n<PotatoBenchmark props={{\"title\":\"Numbers\",\"rows\":[{\"label\":\"RAM\",\"value\":\"64 MiB\"}]}} />\n\n~~~jsx\n<Unknown text={danger()} />\n~~~\n\n[[article|Link]]")
	for _, mode := range privacy.Modes() {
		for _, terminal := range []bool{false, true} {
			out, terms, err := markdownMode(src, "mdx", nil, terminal, mode)
			if err != nil {
				t.Fatal(err)
			}
			for _, marker := range []string{"Quoted &amp; &lt;script&gt;", "<figcaption>Writer</figcaption>", "64 MiB", privacy.Path(mode, "/en/blog/article"), "Unknown"} {
				if !strings.Contains(string(out), marker) {
					t.Fatal(marker, string(out))
				}
			}
			if strings.Contains(string(out), "<script>") || !strings.Contains(strings.Join(terms, " "), "quoted") {
				t.Fatal(string(out), terms)
			}
		}
	}
	for _, s := range []string{
		"<PotatoQuote text={process.env.SECRET} />",
		"<PotatoQuote text=\"a\" text=\"b\" />",
		"<PotatoQuote props={{\"text\":\"x\",\"Text\":\"y\"}} />",
		"<Unknown text=\"x\" />",
		"<PotatoQuote text=\"x\">child</PotatoQuote>",
		"import Thing from './thing.js'",
		"export const value = 1",
		"Hello {process.env.SECRET}",
		"<script>alert(1)</script>",
		"Text <PotatoQuote text=\"x\" />",
	} {
		if _, _, err := markdown([]byte(s), "mdx"); err == nil {
			t.Fatal("accepted", s)
		}
	}
}
func TestMDXSourceLifecycle(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "article")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	meta := "{\"id\":\"article\",\"status\":\"draft\",\"dialect\":\"mdx\",\"locales\":{\"en\":{\"source\":\"en.mdx\",\"title\":\"Example\"}}}"
	if err := os.WriteFile(filepath.Join(dir, "metadata.json"), []byte(meta), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "en.mdx"), []byte("<PotatoQuote text=\"Public fixture\" />"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := TranslateArticle(root, "article", "bn", "বাংলা"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bn.mdx")); err != nil {
		t.Fatal(err)
	}
	if b, err := Compile(root); err != nil || len(b.Entries) != 0 {
		t.Fatal("draft exposed", err)
	}
	m, err := readMetadata(filepath.Join(dir, "metadata.json"), "article")
	if err != nil {
		t.Fatal(err)
	}
	if m.Locales["bn"].Source != "bn.mdx" {
		t.Fatal(m)
	}
	// Public metadata is explicit. No existing user file is modified.
	m.Status = content.Published
	raw, err := metadataBytes(m)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "metadata.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "bn.mdx"), []byte("<PotatoQuote text=\"বাংলা\" />"), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := Compile(root)
	if err != nil || len(b.Entries) != 2 {
		t.Fatal(err, len(b.Entries))
	}
	if err = content.NewPackage(b).Validate(); err != nil {
		t.Fatal(err)
	}
}

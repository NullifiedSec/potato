package compiler

import (
	"github.com/NullifiedSec/potato/internal/privacy"
	"strings"
	"testing"
)

func TestInlineMath(t *testing.T) {
	source := []byte("Price $50. Inline " + `\(\frac{x^2}{2}\)` + " and " + `**\(a+b\)**` + "; code " + "`" + `\(x\)` + "` and " + `\\(escaped\)`)
	for _, terminal := range []bool{false, true} {
		out, _, err := markdownMode(source, "rich", nil, terminal, privacy.Strict)
		if err != nil {
			t.Fatal(err)
		}
		s := string(out)
		if !strings.Contains(s, "Price $50") || !strings.Contains(s, `<code>\(x\)</code>`) {
			t.Fatal(s)
		}
		if terminal {
			if strings.Contains(s, "<math") || !strings.Contains(s, `<code>\frac{x^2}{2}</code>`) {
				t.Fatal(s)
			}
		} else {
			if strings.Count(s, "<math ") != 2 || strings.Contains(s, `display="block"`) || !strings.Contains(s, "<mfrac>") {
				t.Fatal(s)
			}
		}
	}
	for _, dialect := range []string{"commonmark", "gfm", "extended"} {
		out, _, err := markdown(source, dialect)
		if err != nil || strings.Contains(string(out), "<math") {
			t.Fatal(dialect, err)
		}
	}
	unsafe, _, err := markdown([]byte(`\(\href{javascript:alert(1)}{x}\)`), "rich")
	// KaTeX may reject untrusted commands or show them as inert text.
	if err == nil && (strings.Contains(string(unsafe), `href="`) || strings.Contains(string(unsafe), "<script")) {
		t.Fatal("unsafe math link", string(unsafe))
	}
	for _, source := range []string{`\(\frac{x}\)`, `\( \)`} {
		if _, _, err := markdown([]byte(source), "rich"); err == nil {
			t.Fatal("invalid math accepted", source)
		}
	}
}
func TestGraphDiagrams(t *testing.T) {
	inputs := []string{
		"~~~potato-graph\n" + `{"title":"Pipeline","nodes":[{"id":"A","label":"<script>"},{"id":"B","label":"Compile"},{"id":"C","label":"Serve"}],"edges":[{"from":"A","to":"B"},{"from":"A","to":"C"}]}` + "\n~~~",
		"~~~mermaid\nflowchart TD\nA[<script>] --> B[Compile]\nA --> C[Serve]\n~~~",
	}
	for _, source := range inputs {
		for _, terminal := range []bool{false, true} {
			raw, terms, err := markdownMode([]byte(source), "rich", nil, terminal, privacy.Strict)
			if err != nil {
				t.Fatal(err)
			}
			s := string(raw)
			if strings.Contains(s, "<script>") || !strings.Contains(s, "&lt;script&gt; → Compile") || !strings.Contains(s, "&lt;script&gt; → Serve") || strings.Contains(s, "<svg ") == terminal || !strings.Contains(strings.Join(terms, " "), "compile") {
				t.Fatal(s, terms)
			}
		}
	}
	for _, source := range []string{
		"~~~mermaid\nflowchart TD\nA --> B\nclick A \"javascript:alert(1)\"\n~~~",
		"~~~mermaid\nflowchart LR\nA --> B\n~~~",
		"~~~mermaid\nflowchart TD\nA --> A\n~~~",
		"~~~mermaid\nflowchart TD\nA[X] --> B\nA[Y] --> C\n~~~",
		"~~~potato-graph\n" + `{"title":"X","Title":"Y","nodes":[],"edges":[]}` + "\n~~~",
		"~~~potato-details\n" + `{"title":"X","Title":"Y","body":"Z"}` + "\n~~~",
	} {
		if _, _, err := markdown([]byte(source), "rich"); err == nil {
			t.Fatal("unsupported diagram accepted", source)
		}
	}
}

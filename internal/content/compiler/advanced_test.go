package compiler

import (
	"github.com/NullifiedSec/potato/internal/privacy"
	"strings"
	"testing"
)

func TestRichContent(t *testing.T) {
	source := []byte("## Repeated\n\n## Repeated\n\n" +
		"```potato-toc\n```\n\n" +
		"```math\n\\frac{x^2}{2}\n```\n\n" +
		"```potato-flow\n{\"title\":\"Pipeline\",\"steps\":[\"<script>\",\"Serve\"]}\n```\n\n" +
		"```potato-callout\n{\"kind\":\"note\",\"title\":\"<img>\",\"body\":\"<script>alert(1)</script>\"}\n```\n\n" +
		"```potato-details\n{\"title\":\"More\",\"body\":\"Visible detail\"}\n```\n\n" +
		"```potato-benchmark\n{\"title\":\"Metrics\",\"rows\":[{\"label\":\"One\",\"value\":\"0\"}]}\n```")
	for _, terminal := range []bool{false, true} {
		raw, terms, err := markdownMode(source, "rich", nil, terminal, privacy.Strict)
		if err != nil {
			t.Fatal(err)
		}
		out := string(raw)
		for _, marker := range []string{`href="#repeated"`, `href="#repeated-1"`, "<figcaption>Pipeline</figcaption>", "&lt;script&gt;", "Visible detail", "<th scope=\"row\">One</th>"} {
			if !strings.Contains(out, marker) {
				t.Fatalf("missing %q in %s", marker, out)
			}
		}
		if strings.Contains(out, "<script>") || strings.Contains(out, "<img>") {
			t.Fatal("component markup injection")
		}
		for _, marker := range []string{"<math ", "<svg ", "<details>"} {
			if strings.Contains(out, marker) == terminal {
				t.Fatalf("incorrect terminal fallback for %s", marker)
			}
		}
		if !strings.Contains(strings.Join(terms, " "), "visible detail") {
			t.Fatal("component text not indexed")
		}
	}
	for _, dialect := range []string{"commonmark", "gfm", "extended"} {
		out, _, err := markdown([]byte("```potato-callout\n{\"kind\":\"note\",\"title\":\"A\",\"body\":\"B\"}\n```"), dialect)
		if err != nil || strings.Contains(string(out), "<aside") {
			t.Fatal("non-rich dialect interpreted component")
		}
	}
}

func TestRichRejectsInvalid(t *testing.T) {
	for _, source := range []string{
		"```potato-callout\n{\"kind\":\"unknown\",\"title\":\"A\",\"body\":\"B\"}\n```",
		"```potato-details\n{\"title\":\"A\",\"body\":\"B\",\"script\":\"x\"}\n```",
		"```potato-flow\n{\"title\":\"A\",\"steps\":[\"only one\"]}\n```",
		"```potato-toc\nnonempty\n```",
		"```potato-unknown\n{}\n```",
		"```math\n\\frac{a}\n```",
	} {
		if _, _, err := markdown([]byte(source), "rich"); err == nil {
			t.Fatalf("accepted invalid block: %s", source)
		}
	}
}

func TestMathMLAllowlist(t *testing.T) {
	valid := `<span class="katex"><math xmlns="http://www.w3.org/1998/Math/MathML"><mtext>&lt;script&gt;</mtext></math></span>`
	out, err := safeMathML([]byte(valid))
	if err != nil || !strings.Contains(out, "&lt;script&gt;") {
		t.Fatal(out, err)
	}
	for _, raw := range []string{
		`<span class="katex"><math xmlns="http://www.w3.org/1998/Math/MathML"><mtext onclick="x">x</mtext></math></span>`,
		`<span class="katex"><math xmlns="http://www.w3.org/1998/Math/MathML"><mi href="javascript:x">x</mi></math></span>`,
		`<span class="katex"><math xmlns="http://www.w3.org/1998/Math/MathML"><annotation-xml encoding="text/html"><script/></annotation-xml></math></span>`,
		`<span class="katex"><math xmlns="http://www.w3.org/1998/Math/MathML"><mtext style="background:url(x)">x</mtext></math></span>`,
		`<span class="katex"><math xmlns="http://www.w3.org/1998/Math/MathML"><mi>x</mi></math><math xmlns="http://www.w3.org/1998/Math/MathML"><mi>y</mi></math></span>`,
	} {
		if _, err := safeMathML([]byte(raw)); err == nil {
			t.Fatalf("unsafe renderer output accepted: %s", raw)
		}
	}
}

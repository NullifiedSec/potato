package compiler

import (
	"bytes"
	"context"

	"fmt"
	"html"

	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/yuin/goldmark/util"
	"github.com/NullifiedSec/potato/internal/site/views"
)

type heading struct {
	id, title string
	level     int
}
type advancedBlock struct {
	Kind  string               `json:"kind,omitempty"`
	Title string               `json:"title"`
	Body  string               `json:"body,omitempty"`
	Steps []string             `json:"steps,omitempty"`
	Rows  []views.BenchmarkRow `json:"rows,omitempty"`
}

func validText(s string, max int) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && len(s) <= max
}
func writeComponent(w util.BufWriter, c templ.Component) error {
	var b bytes.Buffer
	if err := c.Render(context.Background(), &b); err != nil {
		return err
	}
	_, err := w.Write(b.Bytes())
	return err
}

func (r richRenderer) advanced(w util.BufWriter, lang, source string) (bool, error) {
	if !r.advancedEnabled {
		return false, nil
	}
	switch lang {
	case "math":
		if !validText(source, 4096) {
			return true, fmt.Errorf("invalid math source")
		}
		if r.terminal {
			_, err := fmt.Fprintf(w, "<pre><code>%s</code></pre>\n", html.EscapeString(strings.TrimSpace(source)))
			return true, err
		}
		result, err := renderMath(source)
		if err != nil {
			return true, err
		}
		_, err = w.WriteString(result + "\n")
		return true, err
	case "dot", "graphviz":
		g, err := parseDOT(source)
		if err != nil {
			return true, err
		}
		return true, renderGraph(w, g, r.terminal)
	case "plantuml":
		s, err := parseSequence(source)
		if err != nil {
			return true, err
		}
		return true, renderSequence(w, s, r.terminal)
	case "potato-graph", "mermaid":
		g, err := parseGraph(lang, source)
		if err != nil {
			return true, err
		}
		return true, renderGraph(w, g, r.terminal)
	case "potato-references":
		return true, r.bibliography(w, source)
	case "potato-toc":
		if strings.TrimSpace(source) == "nested" {
			return true, nestedTOC(w, r.headings)
		}
		if strings.TrimSpace(source) != "" {
			return true, fmt.Errorf("TOC fence must be empty")
		}
		if len(r.headings) == 0 {
			return true, nil
		}
		var b strings.Builder
		b.WriteString("<nav aria-label=\"Contents\"><ol>")
		for _, h := range r.headings {
			fmt.Fprintf(&b, `<li><a href="#%s">%s</a></li>`, html.EscapeString(h.id), html.EscapeString(h.title))
		}
		b.WriteString("</ol></nav>\n")
		_, err := w.WriteString(b.String())
		return true, err
	}
	if decode := components[lang]; decode != nil {
		c, err := decode(source)
		if err != nil {
			return true, err
		}
		return true, c.render(w, r)
	}

	if strings.HasPrefix(lang, "potato-") {
		return true, fmt.Errorf("unknown rich component %q", lang)
	}
	return false, nil
}

// The SVG vocabulary is fixed and every user label is escaped. The visible
// ordered list preserves meaning without SVG support, styles or JavaScript.
func flow(w util.BufWriter, v advancedBlock, terminal bool) error {
	var b strings.Builder
	b.WriteString("<figure>")
	if !terminal {
		height := len(v.Steps)*64 - 12
		fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 %d" width="320" height="%d" aria-hidden="true" class="flow-diagram">`, height, height)
		for i, step := range v.Steps {
			y := i*64 + 2
			fmt.Fprintf(&b, `<rect x="10" y="%d" width="300" height="42" rx="6" fill="none" stroke="currentColor"/><text x="160" y="%d" text-anchor="middle" font-size="14" fill="currentColor">%s</text>`, y, y+26, html.EscapeString(step))
			if i < len(v.Steps)-1 {
				fmt.Fprintf(&b, `<path d="M160 %d v18 m-5 -5 l5 5 5 -5" stroke="currentColor" fill="none"/>`, y+42)
			}
		}
		b.WriteString("</svg>")
	}
	b.WriteString("<figcaption>" + html.EscapeString(v.Title) + "</figcaption><ol>")
	for _, step := range v.Steps {
		b.WriteString("<li>" + html.EscapeString(step) + "</li>")
	}
	b.WriteString("</ol></figure>\n")
	_, err := w.WriteString(b.String())
	return err
}

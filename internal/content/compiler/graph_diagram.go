package compiler

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/util"
	"github.com/NullifiedSec/potato/internal/strictjson"
)

type graphNode struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
type graphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}
type graphSpec struct {
	Title string      `json:"title"`
	Nodes []graphNode `json:"nodes"`
	Edges []graphEdge `json:"edges"`
}

var graphID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,31}$`)
var mermaidEdge = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_]{0,31})(?:\[([^\[\]]+)\])?[ \t]*-->[ \t]*([a-zA-Z][a-zA-Z0-9_]{0,31})(?:\[([^\[\]]+)\])?$`)
var mermaidNode = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_]{0,31})\[([^\[\]]+)\]$`)

func parseGraph(lang, source string) (graphSpec, error) {
	var g graphSpec
	if len(source) > 8192 {
		return g, fmt.Errorf("graph exceeds 8 KiB")
	}
	if lang == "potato-graph" {
		if err := strictjson.Decode([]byte(source), &g); err != nil {
			return g, err
		}
	} else {
		lines := strings.Split(strings.TrimSpace(source), "\n")
		if len(lines) < 2 || (strings.TrimSpace(lines[0]) != "flowchart TD" && strings.TrimSpace(lines[0]) != "graph TD") {
			return g, fmt.Errorf("supported Mermaid subset: flowchart TD")
		}
		g.Title = "Flowchart"
		positions := map[string]int{}
		add := func(id, label string) error {
			if i, ok := positions[id]; ok {
				if label != "" && g.Nodes[i].Label != "" && g.Nodes[i].Label != label {
					return fmt.Errorf("conflicting graph label")
				}
				if label != "" {
					g.Nodes[i].Label = label
				}
				return nil
			}
			positions[id] = len(g.Nodes)
			g.Nodes = append(g.Nodes, graphNode{id, label})
			if len(g.Nodes) > 8 {
				return fmt.Errorf("too many graph nodes")
			}
			return nil
		}
		for _, raw := range lines[1:] {
			line := strings.TrimSpace(raw)
			if line == "" {
				continue
			}
			if m := mermaidEdge.FindStringSubmatch(line); m != nil {
				if err := add(m[1], m[2]); err != nil {
					return g, err
				}
				if err := add(m[3], m[4]); err != nil {
					return g, err
				}
				g.Edges = append(g.Edges, graphEdge{m[1], m[3]})
			} else if m := mermaidNode.FindStringSubmatch(line); m != nil {
				if err := add(m[1], m[2]); err != nil {
					return g, err
				}
			} else {
				return g, fmt.Errorf("unsupported Mermaid statement")
			}
		}
		for i := range g.Nodes {
			if g.Nodes[i].Label == "" {
				g.Nodes[i].Label = g.Nodes[i].ID
			}
		}
	}
	return validateGraph(g)
}
func validateGraph(g graphSpec) (graphSpec, error) {
	if !validText(g.Title, 160) || len(g.Nodes) < 2 || len(g.Nodes) > 8 || len(g.Edges) < 1 || len(g.Edges) > 12 {
		return g, fmt.Errorf("invalid graph dimensions")
	}
	ids := map[string]bool{}
	for _, n := range g.Nodes {
		if !graphID.MatchString(n.ID) || ids[n.ID] || !validText(n.Label, 120) || utf8.RuneCountInString(n.Label) > 28 || strings.ContainsAny(n.Label, "\r\n\t") {
			return g, fmt.Errorf("invalid or duplicate graph node")
		}
		ids[n.ID] = true
	}
	seen := map[graphEdge]bool{}
	for _, e := range g.Edges {
		if !ids[e.From] || !ids[e.To] || e.From == e.To || seen[e] {
			return g, fmt.Errorf("invalid or duplicate graph edge")
		}
		seen[e] = true
	}
	return g, nil
}
func graphTerms(g graphSpec) string {
	parts := []string{g.Title}
	for _, n := range g.Nodes {
		parts = append(parts, n.Label)
	}
	return strings.Join(parts, " ")
}

// Every SVG coordinate is generated from bounded integer indices; labels
// are text only. The edge list and node list preserve meaning without SVG.
func renderGraph(w util.BufWriter, g graphSpec, terminal bool) error {
	var b strings.Builder
	b.WriteString("<figure>")
	positions := map[string]int{}
	for i, n := range g.Nodes {
		positions[n.ID] = i
	}
	if !terminal {
		height := len(g.Nodes)*64 + 8
		width := 316 + len(g.Edges)*12
		fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" aria-hidden="true" class="flow-diagram">`, width, height, width, height)
		for i, n := range g.Nodes {
			y := i*64 + 8
			fmt.Fprintf(&b, `<rect x="8" y="%d" width="280" height="44" rx="6" fill="none" stroke="currentColor"/><text x="148" y="%d" text-anchor="middle" font-size="13" fill="currentColor">%s</text>`, y, y+27, html.EscapeString(n.Label))
		}
		for i, e := range g.Edges {
			a := positions[e.From]*64 + 20 + (i%6)*3
			z := positions[e.To]*64 + 20 + (i%6)*3
			x := 300 + i*12
			fmt.Fprintf(&b, `<path d="M288 %d H%d V%d H288 m5 -4 l-5 4 5 4" fill="none" stroke="currentColor"/>`, a, x, z)
		}
		b.WriteString("</svg>")
	}
	b.WriteString("<figcaption>" + html.EscapeString(g.Title) + "</figcaption><ul>")
	for _, n := range g.Nodes {
		b.WriteString("<li>" + html.EscapeString(n.Label) + "</li>")
	}
	b.WriteString("</ul><ol>")
	for _, e := range g.Edges {
		b.WriteString("<li>" + html.EscapeString(g.Nodes[positions[e.From]].Label) + " → " + html.EscapeString(g.Nodes[positions[e.To]].Label) + "</li>")
	}
	b.WriteString("</ol></figure>\n")
	_, err := w.WriteString(b.String())
	return err
}

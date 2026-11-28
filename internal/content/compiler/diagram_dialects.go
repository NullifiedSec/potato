package compiler

import (
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/util"
)

var dotHeader = regexp.MustCompile("^digraph(?: [a-zA-Z][a-zA-Z0-9_]{0,31})? *\\{$")
var dotNode = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_]{0,31}) *\[label *= *"([^"\r\n\\]+)"\]$`)
var dotEdge = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_]{0,31}) *-> *([a-zA-Z][a-zA-Z0-9_]{0,31})$`)
var umlParticipant = regexp.MustCompile(`^participant +(?:"([^"\r\n\\]+)" +as +)?([a-zA-Z][a-zA-Z0-9_]{0,31})$`)
var umlMessage = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_]{0,31}) *(--?>) *([a-zA-Z][a-zA-Z0-9_]{0,31}) *: *(.+)$`)

func parseDOT(source string) (graphSpec, error) {
	g := graphSpec{Title: "Directed graph"}
	if len(source) > 8192 {
		return g, fmt.Errorf("DOT exceeds 8 KiB")
	}
	lines := strings.Split(strings.TrimSpace(source), "\n")
	if len(lines) < 3 || !dotHeader.MatchString(strings.TrimSpace(lines[0])) || strings.TrimSpace(lines[len(lines)-1]) != "}" {
		return g, fmt.Errorf("expected digraph block")
	}
	positions := map[string]int{}
	add := func(id, label string) error {
		if i, ok := positions[id]; ok {
			if label != "" && g.Nodes[i].Label != "" && g.Nodes[i].Label != label {
				return fmt.Errorf("conflicting DOT node label")
			}
			if label != "" {
				g.Nodes[i].Label = label
			}
			return nil
		}
		if len(g.Nodes) >= 8 {
			return fmt.Errorf("too many DOT nodes")
		}
		positions[id] = len(g.Nodes)
		g.Nodes = append(g.Nodes, graphNode{ID: id, Label: label})
		return nil
	}
	for _, raw := range lines[1 : len(lines)-1] {
		line := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), ";"))
		if line == "" {
			continue
		}
		if m := dotNode.FindStringSubmatch(line); m != nil {
			if err := add(m[1], m[2]); err != nil {
				return g, err
			}
		} else if m := dotEdge.FindStringSubmatch(line); m != nil {
			if err := add(m[1], ""); err != nil {
				return g, err
			}
			if err := add(m[2], ""); err != nil {
				return g, err
			}
			g.Edges = append(g.Edges, graphEdge{From: m[1], To: m[2]})
		} else {
			return g, fmt.Errorf("unsupported DOT statement")
		}
	}
	for i := range g.Nodes {
		if g.Nodes[i].Label == "" {
			g.Nodes[i].Label = g.Nodes[i].ID
		}
	}
	return validateGraph(g)
}

type sequenceMessage struct {
	from, to, label string
	dashed          bool
}
type sequenceSpec struct {
	nodes    []graphNode
	messages []sequenceMessage
}

func parseSequence(source string) (sequenceSpec, error) {
	var s sequenceSpec
	if len(source) > 8192 {
		return s, fmt.Errorf("sequence exceeds 8 KiB")
	}
	lines := strings.Split(strings.TrimSpace(source), "\n")
	if len(lines) < 4 || strings.TrimSpace(lines[0]) != "@startuml" || strings.TrimSpace(lines[len(lines)-1]) != "@enduml" {
		return s, fmt.Errorf("expected PlantUML sequence")
	}
	ids := map[string]bool{}
	for _, raw := range lines[1 : len(lines)-1] {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if m := umlParticipant.FindStringSubmatch(line); m != nil {
			label := m[1]
			if label == "" {
				label = m[2]
			}
			if ids[m[2]] || len(s.nodes) >= 6 || len(s.messages) > 0 || !validText(label, 120) || len([]rune(label)) > 20 {
				return s, fmt.Errorf("invalid participant")
			}
			ids[m[2]] = true
			s.nodes = append(s.nodes, graphNode{ID: m[2], Label: label})
		} else if m := umlMessage.FindStringSubmatch(line); m != nil {
			if !ids[m[1]] || !ids[m[3]] || m[1] == m[3] || len(s.messages) >= 16 || !validText(m[4], 160) || len([]rune(m[4])) > 40 || strings.ContainsAny(m[4], "\r\n\t") {
				return s, fmt.Errorf("invalid sequence message")
			}
			s.messages = append(s.messages, sequenceMessage{m[1], m[3], m[4], m[2] == "-->"})
		} else {
			return s, fmt.Errorf("unsupported PlantUML statement")
		}
	}
	if len(s.nodes) < 2 || len(s.messages) == 0 {
		return s, fmt.Errorf("empty sequence")
	}
	return s, nil
}
func (s sequenceSpec) terms() string {
	var parts []string
	for _, n := range s.nodes {
		parts = append(parts, n.Label)
	}
	for _, m := range s.messages {
		parts = append(parts, m.label)
	}
	return strings.Join(parts, " ")
}
func renderSequence(w util.BufWriter, s sequenceSpec, terminal bool) error {
	var b strings.Builder
	b.WriteString("<figure>")
	positions := map[string]int{}
	labels := map[string]string{}
	width := len(s.nodes) * 180
	height := len(s.messages)*54 + 72
	for i, n := range s.nodes {
		positions[n.ID] = i*180 + 90
		labels[n.ID] = n.Label
	}
	if !terminal {
		fmt.Fprintf(&b, "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 %d %d\" width=\"%d\" height=\"%d\" aria-hidden=\"true\" class=\"flow-diagram\">", width, height, width, height)
		for _, n := range s.nodes {
			x := positions[n.ID]
			fmt.Fprintf(&b, "<rect x=\"%d\" y=\"4\" width=\"168\" height=\"34\" fill=\"none\" stroke=\"currentColor\"/><text x=\"%d\" y=\"25\" text-anchor=\"middle\" font-size=\"12\" fill=\"currentColor\">%s</text><path d=\"M%d 38 V%d\" stroke=\"currentColor\" stroke-dasharray=\"4 4\"/>", x-84, x, html.EscapeString(n.Label), x, height-4)
		}
		for i, m := range s.messages {
			a, z := positions[m.from], positions[m.to]
			y := 64 + i*54
			d := 1
			if z < a {
				d = -1
			}
			dash := ""
			if m.dashed {
				dash = " stroke-dasharray=\"5 4\""
			}
			fmt.Fprintf(&b, "<text x=\"%d\" y=\"%d\" text-anchor=\"middle\" font-size=\"12\" fill=\"currentColor\">%s</text><path d=\"M%d %d H%d m%d -5 l%d 5 %d 5\" fill=\"none\" stroke=\"currentColor\"%s/>", (a+z)/2, y-8, html.EscapeString(m.label), a, y, z, -7*d, 7*d, -7*d, dash)
		}
		b.WriteString("</svg>")
	}
	b.WriteString("<figcaption>Sequence diagram</figcaption><ol>")
	for _, m := range s.messages {
		fmt.Fprintf(&b, "<li>%s → %s: %s</li>", html.EscapeString(labels[m.from]), html.EscapeString(labels[m.to]), html.EscapeString(m.label))
	}
	b.WriteString("</ol></figure>\n")
	_, err := w.WriteString(b.String())
	return err
}

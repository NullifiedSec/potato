package compiler

import (
	"bytes"
	"fmt"
	"html"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var kindInlineMath = ast.NewNodeKind("InlineMath")

type inlineMath struct {
	ast.BaseInline
	tex string
}

func (n *inlineMath) Kind() ast.NodeKind { return kindInlineMath }
func (n *inlineMath) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"TeX": n.tex}, nil)
}

type mathParser struct{}

func (mathParser) Trigger() []byte { return []byte{'\\'} }
func (mathParser) Parse(_ ast.Node, r text.Reader, _ parser.Context) ast.Node {
	line, _ := r.PeekLine()
	if !bytes.HasPrefix(line, []byte(`\(`)) {
		return nil
	}
	// A single line, explicit delimiters, no dollar/currency ambiguity.
	// Bound scanning even for unmatched delimiters.
	end := min(len(line), 4100)
	for i := 2; i+1 < end; i++ {
		if line[i] == '\r' || line[i] == '\n' {
			return nil
		}
		if line[i] == '\\' {
			if line[i+1] == ')' {
				n := &inlineMath{tex: string(line[2:i])}
				r.Advance(i + 2)
				return n
			}
			// Escaped backslash is not a closer.
			if line[i+1] == '\\' {
				i++
			}
		}
	}
	return nil
}
func (r *richRenderer) inlineMath(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	tex := strings.TrimSpace(n.(*inlineMath).tex)
	if !validText(tex, 4096) {
		return ast.WalkStop, fmt.Errorf("invalid inline math")
	}
	r.inlineCount++
	if r.inlineCount > 32 {
		return ast.WalkStop, fmt.Errorf("inline math count exceeds 32")
	}
	if r.terminal {
		_, err := fmt.Fprintf(w, "<code>%s</code>", html.EscapeString(tex))
		return ast.WalkSkipChildren, err
	}
	result, err := renderMathMode(tex, false)
	if err != nil {
		return ast.WalkStop, err
	}
	_, err = w.WriteString(result)
	return ast.WalkSkipChildren, err
}

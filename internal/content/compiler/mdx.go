package compiler

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var kindMDX = ast.NewNodeKind("DeclarativeMDX")

type mdxBlock struct {
	ast.BaseBlock
	value component
	err   error
}

func (n *mdxBlock) Kind() ast.NodeKind            { return kindMDX }
func (n *mdxBlock) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

var jsxName = regexp.MustCompile("^<([A-Z][a-zA-Z0-9]*)")
var jsxProp = regexp.MustCompile("^[a-z][a-zA-Z0-9]*$")
var pascalBoundary = regexp.MustCompile("([a-z0-9])([A-Z])")

// A single standalone JSX-like element. No JS evaluator, imports, spread,
// arbitrary HTML, nested children, or dynamic attributes.
func decodeMDX(line string) (component, error) {
	if len(line) > 8192 || !strings.HasSuffix(line, "/>") {
		return component{}, fmt.Errorf("MDX component must be self-closing and at most 8 KiB")
	}
	m := jsxName.FindStringSubmatch(line)
	if m == nil {
		return component{}, fmt.Errorf("expected registered component")
	}
	name := strings.ToLower(pascalBoundary.ReplaceAllString(m[1], "$1-$2"))
	decode := components[name]
	if decode == nil {
		return component{}, fmt.Errorf("unknown MDX component %s", m[1])
	}
	// A JSON object in the explicit props attribute supports structured data,
	// but never evaluates JS. String attributes use XML's strict quoting.
	tail := strings.TrimSpace(line[len(m[0]) : len(line)-2])
	if strings.HasPrefix(tail, "props={") && strings.HasSuffix(tail, "}") {
		raw := strings.TrimSpace(tail[len("props={") : len(tail)-1])
		if !strings.HasPrefix(raw, "{") || !strings.HasSuffix(raw, "}") {
			return component{}, fmt.Errorf("MDX props requires a literal JSON object")
		}
		return decode(raw)
	}
	d := xml.NewDecoder(strings.NewReader(line))
	d.Strict = true
	token, err := d.Token()
	if err != nil {
		return component{}, err
	}
	start, ok := token.(xml.StartElement)
	if !ok || start.Name.Space != "" || start.Name.Local != m[1] {
		return component{}, fmt.Errorf("invalid MDX tag")
	}
	props := map[string]string{}
	for _, attr := range start.Attr {
		if attr.Name.Space != "" || !jsxProp.MatchString(attr.Name.Local) {
			return component{}, fmt.Errorf("invalid MDX prop")
		}
		if _, ok := props[attr.Name.Local]; ok {
			return component{}, fmt.Errorf("duplicate MDX prop")
		}
		props[attr.Name.Local] = attr.Value
	}
	token, err = d.Token()
	if err != nil {
		return component{}, err
	}
	if end, ok := token.(xml.EndElement); !ok || end.Name != start.Name {
		return component{}, fmt.Errorf("invalid MDX closing tag")
	}
	if _, err = d.Token(); err != io.EOF {
		return component{}, fmt.Errorf("trailing MDX markup")
	}
	raw, err := json.Marshal(props)
	if err != nil {
		return component{}, err
	}
	return decode(string(raw))
}

type mdxParser struct{}

func (mdxParser) Trigger() []byte { return []byte{'<'} }
func (mdxParser) Open(_ ast.Node, r text.Reader, _ parser.Context) (ast.Node, parser.State) {
	line, _ := r.PeekLine()
	if !jsxName.Match(bytes.TrimSpace(line)) {
		return nil, parser.NoChildren
	}
	c, err := decodeMDX(strings.TrimSpace(string(line)))
	r.AdvanceToEOL()
	return &mdxBlock{value: c, err: err}, parser.NoChildren
}
func (mdxParser) Continue(ast.Node, text.Reader, parser.Context) parser.State { return parser.Close }
func (mdxParser) Close(ast.Node, text.Reader, parser.Context)                 {}
func (mdxParser) CanInterruptParagraph() bool                                 { return true }
func (mdxParser) CanAcceptIndentedLine() bool                                 { return false }
func (r richRenderer) mdx(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	b := n.(*mdxBlock)
	if b.err != nil {
		return ast.WalkStop, b.err
	}
	return ast.WalkSkipChildren, b.value.render(w, r)
}
func validateMDX(doc ast.Node, source []byte) error {
	return ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch x := n.(type) {
		case *ast.FencedCodeBlock, *ast.CodeBlock, *ast.CodeSpan, *mdxBlock:
			return ast.WalkSkipChildren, nil
		case *ast.HTMLBlock, *ast.RawHTML:
			return ast.WalkStop, fmt.Errorf("raw HTML or inline JSX is not supported in declarative MDX")
		case *ast.Paragraph:
			raw := strings.TrimSpace(string(x.Text(source)))
			if strings.HasPrefix(raw, "import ") || strings.HasPrefix(raw, "export ") {
				return ast.WalkStop, fmt.Errorf("MDX module syntax is not supported")
			}
		case *ast.Text:
			raw := x.Segment.Value(source)
			for i, c := range raw {
				if c == '{' || c == '}' {
					if i == 0 || raw[i-1] != '\\' {
						return ast.WalkStop, fmt.Errorf("MDX expressions are not supported; escape literal braces or use code")
					}
				}
			}
		}
		return ast.WalkContinue, nil
	})
}

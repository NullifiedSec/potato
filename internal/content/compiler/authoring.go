package compiler

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/strictjson"
)

var kindReference = ast.NewNodeKind("AuthorReference")
var refID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

type authorRef struct {
	ast.BaseInline
	key, label, locale string
	cite               bool
}

func (n *authorRef) Kind() ast.NodeKind { return kindReference }
func (n *authorRef) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"key": n.key}, nil)
}
func (n *authorRef) Text(_ []byte) []byte { return []byte(n.label) }

type referenceParser struct{}

func (referenceParser) Trigger() []byte { return []byte{'['} }
func (referenceParser) Parse(_ ast.Node, r text.Reader, _ parser.Context) ast.Node {
	line, _ := r.PeekLine()
	s := string(line[:min(len(line), 512)])
	if strings.HasPrefix(s, "[@") {
		end := strings.IndexByte(s, ']')
		if end < 3 {
			return nil
		}
		key := s[2:end]
		if !refID.MatchString(key) {
			return nil
		}
		r.Advance(end + 1)
		return &authorRef{key: key, label: key, cite: true}
	}
	if !strings.HasPrefix(s, "[[") {
		return nil
	}
	end := strings.Index(s, "]]")
	if end < 2 {
		return nil
	}
	target, label, hasLabel := strings.Cut(s[2:end], "|")
	locale, key, hasLocale := strings.Cut(target, ":")
	if !hasLocale {
		key = locale
		locale = ""
	} else if _, ok := content.Locale(locale); !ok {
		return nil
	}
	if len(key) > 100 || !slugPattern.MatchString(key) {
		return nil
	}
	if !hasLabel {
		label = key
	}
	if !validText(label, 160) || strings.ContainsAny(label, "[]\r\n\t") {
		return nil
	}
	r.Advance(end + 2)
	return &authorRef{key: key, label: label, locale: locale}
}

type reference struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Author string `json:"author,omitempty"`
	Year   string `json:"year,omitempty"`
	URL    string `json:"url,omitempty"`
}

func parseReferences(source string) ([]reference, error) {
	var rows []reference
	if len(source) > 8192 {
		return nil, fmt.Errorf("references exceed 8 KiB")
	}
	if err := strictjson.Decode([]byte(source), &rows); err != nil {
		return nil, err
	}
	if len(rows) < 1 || len(rows) > 32 {
		return nil, fmt.Errorf("invalid reference count")
	}
	seen := map[string]bool{}
	for _, v := range rows {
		if !refID.MatchString(v.ID) || seen[v.ID] || !validText(v.Title, 256) || len(v.Author) > 160 || len(v.Year) > 16 || len(v.URL) > 1024 {
			return nil, fmt.Errorf("invalid reference")
		}
		seen[v.ID] = true
		if v.URL != "" {
			u, err := url.Parse(v.URL)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(v.URL, "\\") || strings.ContainsFunc(v.URL, unicode.IsSpace) || strings.ContainsFunc(v.URL, unicode.IsControl) {
				return nil, fmt.Errorf("reference URL must be HTTPS")
			}
		}
	}
	return rows, nil
}
func (r richRenderer) reference(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	ref := n.(*authorRef)
	for p := n.Parent(); p != nil; p = p.Parent() {
		switch p.Kind() {
		case ast.KindLink, ast.KindImage:
			return ast.WalkStop, fmt.Errorf("nested author reference")
		}
	}
	if ref.cite {
		i, ok := r.references[ref.key]
		if !ok {
			return ast.WalkStop, fmt.Errorf("undefined citation %q", ref.key)
		}
		_, err := fmt.Fprintf(w, `<a href="#potato-ref-%s">[%d]</a>`, ref.key, i+1)
		return ast.WalkSkipChildren, err
	}
	locale := ref.locale
	if locale == "" {
		locale = "en"
		if r.media != nil {
			locale = r.media.locale
		}
	}
	path := privacy.Path(r.mode, "/"+locale+"/blog/"+ref.key)
	_, err := fmt.Fprintf(w, `<a href="%s">%s</a>`, path, html.EscapeString(ref.label))
	return ast.WalkSkipChildren, err
}
func (r richRenderer) bibliography(w util.BufWriter, source string) error {
	rows, err := parseReferences(source)
	if err != nil {
		return err
	}
	_, err = w.WriteString("<ol>")
	if err != nil {
		return err
	}
	for _, v := range rows {
		if _, err = fmt.Fprintf(w, `<li id="potato-ref-%s">`, v.ID); err != nil {
			return err
		}
		if v.Author != "" {
			if _, err = w.WriteString(html.EscapeString(v.Author) + ". "); err != nil {
				return err
			}
		}
		if v.URL != "" {
			_, err = fmt.Fprintf(w, `<a href="%s" rel="noreferrer noopener">%s</a>`, html.EscapeString(v.URL), html.EscapeString(v.Title))
		} else {
			_, err = w.WriteString(html.EscapeString(v.Title))
		}
		if err != nil {
			return err
		}
		if v.Year != "" {
			if _, err = w.WriteString(" (" + html.EscapeString(v.Year) + ")"); err != nil {
				return err
			}
		}
		if _, err = w.WriteString("</li>"); err != nil {
			return err
		}
	}
	_, err = w.WriteString("</ol>\n")
	return err
}

// Nest under the nearest preceding heading of lower level, not imaginary
// intermediate levels. Each sublist belongs to the preceding list item.
func nestedTOC(w util.BufWriter, headings []heading) error {
	if len(headings) == 0 {
		return nil
	}
	children := make([][]int, len(headings)+1)
	stack := []int{}
	for i, h := range headings {
		for len(stack) > 0 && headings[stack[len(stack)-1]].level >= h.level {
			stack = stack[:len(stack)-1]
		}
		parent := 0
		if len(stack) > 0 {
			parent = stack[len(stack)-1] + 1
		}
		children[parent] = append(children[parent], i)
		stack = append(stack, i)
	}
	var b strings.Builder
	b.WriteString(`<nav aria-label="Contents">`)
	var emit func(int)
	emit = func(parent int) {
		if len(children[parent]) == 0 {
			return
		}
		b.WriteString("<ol>")
		for _, i := range children[parent] {
			h := headings[i]
			fmt.Fprintf(&b, `<li><a href="#%s">%s</a>`, html.EscapeString(h.id), html.EscapeString(h.title))
			emit(i + 1)
			b.WriteString("</li>")
		}
		b.WriteString("</ol>")
	}
	emit(0)
	b.WriteString("</nav>\n")
	_, err := w.WriteString(b.String())
	return err
}

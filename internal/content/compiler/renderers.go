package compiler

import (
	"bytes"
	"fmt"
	"html"
	"strings"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/privacy"
)

type richRenderer struct {
	media           *mediaResolver
	terminal        bool
	mode            privacy.Mode
	advancedEnabled bool
	mdxEnabled      bool
	headings        []heading
	inlineCount     int
	references      map[string]int
}

func (r *richRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindImage, r.image)
	if r.advancedEnabled {
		reg.Register(kindInlineMath, r.inlineMath)
		reg.Register(kindReference, r.reference)
	}
	if r.mdxEnabled {
		reg.Register(kindMDX, r.mdx)
	}
	reg.Register(extast.KindTaskCheckBox, r.task)
	if !r.terminal {
		reg.Register(ast.KindCodeBlock, r.indentedCode)
	}
	if !r.terminal || r.advancedEnabled {
		reg.Register(ast.KindFencedCodeBlock, r.code)
	}
}

func (r richRenderer) image(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	img := n.(*ast.Image)
	if r.media == nil {
		return ast.WalkStop, fmt.Errorf("images require a local content asset context")
	}
	key, asset, err := r.media.resolve(string(img.Destination))
	if err != nil {
		return ast.WalkStop, err
	}
	alt := html.EscapeString(string(img.Text(source)))
	if r.terminal {
		if alt != "" {
			_, err = fmt.Fprintf(w, "<span class=\"image-alt\">%s</span>", alt)
		}
	} else {
		if candidates := r.media.candidates[key]; len(candidates) > 0 {
			var sources []string
			for _, c := range candidates {
				sources = append(sources, fmt.Sprintf("%s %dw", privacy.Path(r.mode, r.media.url(c.key)), c.width))
			}
			_, err = fmt.Fprintf(w, `<img src="%s" srcset="%s" sizes="(max-width: 50rem) calc(100vw - 2rem), 48rem" alt="%s" width="%d" height="%d" loading="lazy" decoding="async">`, privacy.Path(r.mode, r.media.url(key)), strings.Join(sources, ", "), alt, asset.Width, asset.Height)
		} else {
			_, err = fmt.Fprintf(w, `<img src="%s" alt="%s" width="%d" height="%d" loading="lazy" decoding="async">`, privacy.Path(r.mode, r.media.url(key)), alt, asset.Width, asset.Height)
		}
	}
	return ast.WalkSkipChildren, err
}

func (r richRenderer) code(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	block := n.(*ast.FencedCodeBlock)
	lang := string(block.Language(source))
	code := fenceSource(block, source)
	if handled, err := r.advanced(w, lang, code); handled {
		return ast.WalkSkipChildren, err
	}
	if r.terminal {
		_, err := fmt.Fprintf(w, "<pre><code>%s</code></pre>\n", html.EscapeString(code))
		return ast.WalkSkipChildren, err
	}
	// Limit lexer work; unknown languages and large fences remain readable.
	var lexer chroma.Lexer
	if len(lang) > 0 && len(lang) <= 40 && len(code) <= 64<<10 {
		lexer = lexers.Get(lang)
	}
	if lexer != nil {
		it, err := lexer.Tokenise(nil, code)
		if err == nil {
			var b bytes.Buffer
			err = chromahtml.New(chromahtml.WithClasses(true), chromahtml.WithPreWrapper(focusPre{})).Format(&b, styles.Get("github"), it)
			if err == nil {
				_, err = w.Write(b.Bytes())
				return ast.WalkSkipChildren, err
			}
		}
	}
	_, err := fmt.Fprintf(w, "<pre tabindex=\"0\"><code>%s</code></pre>\n", html.EscapeString(strings.Clone(code)))
	return ast.WalkSkipChildren, err
}

func fenceSource(block *ast.FencedCodeBlock, source []byte) string {
	var code bytes.Buffer
	for i := 0; i < block.Lines().Len(); i++ {
		segment := block.Lines().At(i)
		code.Write(segment.Value(source))
	}
	return code.String()
}

// Task lists are read-only; expose their task text as an accessible name.
func (r richRenderer) task(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	label := strings.TrimSpace(string(n.Parent().Text(source)))
	if label == "" {
		locale := "en"
		if r.media != nil {
			locale = r.media.locale
		}
		label = content.LabelsFor(locale).Task
	}
	checked := ""
	if n.(*extast.TaskCheckBox).IsChecked {
		checked = " checked"
	}
	_, err := fmt.Fprintf(w, `<input type="checkbox" disabled%s aria-label="%s"> `, checked, html.EscapeString(label))
	return ast.WalkContinue, err
}

type focusPre struct{}

func (focusPre) Start(code bool, attrs string) string {
	suffix := ""
	if code {
		suffix = "<code>"
	}
	return "<pre tabindex=\"0\"" + attrs + ">" + suffix
}
func (focusPre) End(code bool) string {
	if code {
		return "</code></pre>"
	}
	return "</pre>"
}
func (r richRenderer) indentedCode(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	var b bytes.Buffer
	for i := 0; i < n.Lines().Len(); i++ {
		seg := n.Lines().At(i)
		b.Write(seg.Value(source))
	}
	_, err := fmt.Fprintf(w, `<pre tabindex="0"><code>%s</code></pre>`, html.EscapeString(b.String()))
	return ast.WalkSkipChildren, err
}

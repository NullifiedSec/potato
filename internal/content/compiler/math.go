package compiler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const mathNS = "http://www.w3.org/1998/Math/MathML"
const mathScript = `const fs=require("node:fs");const k=require(process.argv[1]);if(k.version!=="0.19.1")throw Error("unexpected KaTeX version");const tex=fs.readFileSync(0,"utf8");process.stdout.write(k.renderToString(tex,{output:"mathml",displayMode:process.argv[2]==="display",throwOnError:true,trust:false,strict:"error",maxExpand:100,maxSize:10}));`

func mathTool() (node, lib, lock string, err error) {
	node, err = exec.LookPath("node")
	if err != nil {
		return "", "", "", fmt.Errorf("math requires Node: %w", err)
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", "", "", err
	}
	for {
		lock = filepath.Join(dir, "tools/math/package-lock.json")
		if _, e := os.Stat(lock); e == nil {
			lib = filepath.Join(dir, "tools/math/node_modules/katex/dist/katex.js")
			if _, err = os.Stat(lib); err != nil {
				return "", "", "", fmt.Errorf("install math tools with npm ci --prefix tools/math --ignore-scripts: %w", err)
			}
			return node, lib, lock, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", "", "", fmt.Errorf("math tool lockfile not found")
}

// MathFingerprint covers the actual loaded JS and lockfile plus Node version.
// The embedded renderer script is covered by the Go generator executable hash.
func MathFingerprint() (string, error) {
	node, lib, lock, err := mathTool()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, p := range []string{lib, lock} {
		data, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		hashField(h, data)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	version, err := exec.CommandContext(ctx, node, "--version").Output()
	if err != nil {
		return "", err
	}
	hashField(h, version)
	hashField(h, []byte(node))
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

type boundedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, fmt.Errorf("math output exceeds limit")
	}
	return b.Buffer.Write(p)
}

func renderMath(tex string) (string, error) { return renderMathMode(tex, true) }
func renderMathMode(tex string, display bool) (string, error) {
	tex = strings.TrimSpace(tex)
	if tex == "" || len(tex) > 4096 {
		return "", fmt.Errorf("math source must be 1–4096 bytes")
	}
	node, lib, _, err := mathTool()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	mode := "inline"
	if display {
		mode = "display"
	}
	cmd := exec.CommandContext(ctx, node, "--max-old-space-size=64", "-e", mathScript, lib, mode)
	cmd.Stdin = strings.NewReader(tex)
	// Prevent ambient Node preload/module options from altering the tool.
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "NODE_OPTIONS=") && !strings.HasPrefix(v, "NODE_PATH=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	out := &boundedBuffer{limit: 128 << 10}
	cmd.Stdout = out
	if err = cmd.Run(); err != nil {
		return "", fmt.Errorf("KaTeX rejected formula or exceeded resource budget: %w", err)
	}
	return safeMathML(out.Bytes())
}

// Reconstruct a narrow, inert MathML subset, rather than injecting arbitrary
// renderer output. No href, style, events, foreign markup or annotation-xml.
func safeMathML(raw []byte) (string, error) {
	d := xml.NewDecoder(bytes.NewReader(raw))
	var b strings.Builder
	tags := strings.Fields("math semantics annotation mrow mi mn mo mtext mspace mfrac msqrt mroot msup msub msubsup mover munder munderover mtable mtr mtd mstyle mpadded mphantom menclose mmultiscripts mprescripts none")
	attrs := strings.Fields("display encoding mathvariant mathsize mathcolor mathbackground stretchy fence separator symmetric largeop movablelimits accent accentunder lspace rspace minsize maxsize width height depth linethickness bevelled scriptlevel displaystyle rowspacing columnspacing rowalign columnalign notation voffset")
	contains := func(xs []string, x string) bool {
		for _, v := range xs {
			if v == x {
				return true
			}
		}
		return false
	}
	depth, roots, mathRoots := 0, 0, 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth > 64 {
				return "", fmt.Errorf("math nesting limit")
			}
			if depth == 1 {
				roots++
				if roots != 1 || t.Name.Space != "" || t.Name.Local != "span" || len(t.Attr) != 1 || t.Attr[0].Name.Local != "class" || t.Attr[0].Value != "katex" {
					return "", fmt.Errorf("invalid KaTeX wrapper")
				}
				continue
			}
			if t.Name.Space != mathNS || !contains(tags, t.Name.Local) || (depth == 2 && t.Name.Local != "math") || (depth > 2 && t.Name.Local == "math") {
				return "", fmt.Errorf("unsupported MathML element")
			}
			b.WriteString("<" + t.Name.Local)
			if depth == 2 {
				mathRoots++
				if mathRoots != 1 {
					return "", fmt.Errorf("multiple MathML roots")
				}
				b.WriteString(` xmlns="http://www.w3.org/1998/Math/MathML"`)
			}
			seen := map[string]bool{}
			for _, a := range t.Attr {
				if a.Name.Space == "" && a.Name.Local == "xmlns" && a.Value == mathNS && depth == 2 {
					continue
				}
				if a.Name.Space != "" || !contains(attrs, a.Name.Local) || seen[a.Name.Local] || len(a.Value) > 256 {
					return "", fmt.Errorf("unsupported MathML attribute")
				}
				seen[a.Name.Local] = true
				if a.Name.Local == "encoding" && (t.Name.Local != "annotation" || a.Value != "application/x-tex") {
					return "", fmt.Errorf("invalid math annotation")
				}
				b.WriteString(" " + a.Name.Local + "=\"" + html.EscapeString(a.Value) + "\"")
			}
			b.WriteByte('>')
		case xml.EndElement:
			if depth > 1 {
				b.WriteString("</" + t.Name.Local + ">")
			}
			depth--
		case xml.CharData:
			if depth > 1 {
				b.WriteString(html.EscapeString(string(t)))
			} else if strings.TrimSpace(string(t)) != "" {
				return "", fmt.Errorf("unexpected math text")
			}
		default:
			return "", fmt.Errorf("unexpected math markup")
		}
	}
	if depth != 0 || roots != 1 || mathRoots != 1 || !strings.HasPrefix(b.String(), "<math ") {
		return "", fmt.Errorf("incomplete MathML")
	}
	return b.String(), nil
}

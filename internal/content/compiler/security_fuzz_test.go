package compiler

import (
	"strings"
	"testing"
)

func FuzzMathML(f *testing.F) {
	f.Add(`<span class="katex"><math xmlns="http://www.w3.org/1998/Math/MathML"><mi>x</mi></math></span>`)
	f.Add(`<span class="katex"><math xmlns="http://www.w3.org/1998/Math/MathML"><annotation-xml><script/></annotation-xml></math></span>`)
	f.Add("<script>alert(1)</script>")
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 128<<10 {
			return
		}
		out, err := safeMathML([]byte(s))
		if err != nil {
			return
		}
		for _, bad := range []string{"<script", "<annotation-xml", "<iframe", " href=", " style=", " onclick="} {
			if strings.Contains(out, bad) {
				t.Fatalf("unsafe output %q", bad)
			}
		}
	})
}

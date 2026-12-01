package compiler

import (
	"fmt"
	"html"
	"io"
	"regexp"
	"strings"

	"github.com/a-h/templ"
	"github.com/yuin/goldmark/util"
	"github.com/NullifiedSec/potato/internal/site/views"
	"github.com/NullifiedSec/potato/internal/strictjson"
)

// Trusted compile-time components share one decode/validate/index/render
// contract. No runtime plugin loading or document-supplied executable code.
type component struct {
	text   string
	render func(util.BufWriter, richRenderer) error
}
type componentDecoder func(string) (component, error)
type componentRegistry map[string]componentDecoder

var componentName = regexp.MustCompile(`^potato-[a-z][a-z0-9-]{0,39}$`)

func (r componentRegistry) register(name string, decode componentDecoder) error {
	if !componentName.MatchString(name) || decode == nil || r[name] != nil {
		return fmt.Errorf("invalid or duplicate component %q", name)
	}
	switch name {
	case "potato-toc", "potato-graph", "potato-references":
		return fmt.Errorf("reserved component name")
	}
	r[name] = decode
	return nil
}
func typedComponent[T any](validate func(T) error, index func(T) string, render func(util.BufWriter, richRenderer, T) error) componentDecoder {
	return func(source string) (component, error) {
		var v T
		if len(source) > 8192 {
			return component{}, fmt.Errorf("component exceeds 8 KiB")
		}
		if err := strictjson.Decode([]byte(source), &v); err != nil {
			return component{}, err
		}
		if err := validate(v); err != nil {
			return component{}, err
		}
		return component{text: index(v), render: func(w util.BufWriter, r richRenderer) error { return render(w, r, v) }}, nil
	}
}
func advancedText(v advancedBlock) string {
	parts := []string{v.Title, v.Body, strings.Join(v.Steps, " ")}
	for _, row := range v.Rows {
		parts = append(parts, row.Label, row.Value)
	}
	return strings.Join(parts, " ")
}
func validateAdvanced(lang string, v advancedBlock) error {
	if !validText(v.Title, 160) {
		return fmt.Errorf("component requires title")
	}
	switch lang {
	case "potato-callout":
		if (v.Kind != "note" && v.Kind != "tip" && v.Kind != "warning") || !validText(v.Body, 2048) || len(v.Steps) != 0 || len(v.Rows) != 0 {
			return fmt.Errorf("invalid callout")
		}
	case "potato-details":
		if v.Kind != "" || !validText(v.Body, 2048) || len(v.Steps) != 0 || len(v.Rows) != 0 {
			return fmt.Errorf("invalid details")
		}
	case "potato-benchmark":
		if v.Kind != "" || v.Body != "" || len(v.Steps) != 0 || len(v.Rows) < 1 || len(v.Rows) > 20 {
			return fmt.Errorf("invalid benchmark")
		}
		for _, row := range v.Rows {
			if !validText(row.Label, 120) || !validText(row.Value, 120) {
				return fmt.Errorf("invalid benchmark row")
			}
		}
	case "potato-flow":
		if v.Kind != "" || v.Body != "" || len(v.Rows) != 0 || len(v.Steps) < 2 || len(v.Steps) > 8 {
			return fmt.Errorf("invalid flow")
		}
		for _, step := range v.Steps {
			if !validText(step, 120) || len([]rune(step)) > 28 || strings.ContainsAny(step, "\r\n\t") {
				return fmt.Errorf("invalid flow step")
			}
		}
	}
	return nil
}

type quoteBlock struct {
	Text        string `json:"text"`
	Attribution string `json:"attribution,omitempty"`
}

var components = func() componentRegistry {
	r := componentRegistry{}
	must := func(name string, d componentDecoder) {
		if err := r.register(name, d); err != nil {
			panic(err)
		}
	}
	for _, name := range []string{"potato-callout", "potato-details", "potato-benchmark", "potato-flow"} {
		must(name, typedComponent(func(v advancedBlock) error { return validateAdvanced(name, v) }, advancedText, func(w util.BufWriter, r richRenderer, v advancedBlock) error {
			var c templ.Component
			switch name {
			case "potato-callout":
				c = views.Callout(v.Kind, v.Title, v.Body)
			case "potato-details":
				c = views.Details(v.Title, v.Body, r.terminal)
			case "potato-benchmark":
				c = views.Benchmark(v.Title, v.Rows)
			case "potato-flow":
				return flow(w, v, r.terminal)
			}
			return writeComponent(w, c)
		}))
	}
	must("potato-quote", typedComponent(func(v quoteBlock) error {
		if !validText(v.Text, 2048) || len(v.Attribution) > 160 {
			return fmt.Errorf("invalid quote")
		}
		return nil
	}, func(v quoteBlock) string { return v.Text + " " + v.Attribution }, func(w util.BufWriter, _ richRenderer, v quoteBlock) error {
		if _, err := io.WriteString(w, "<figure><blockquote><p>"+html.EscapeString(v.Text)+"</p></blockquote>"); err != nil {
			return err
		}
		if v.Attribution != "" {
			if _, err := io.WriteString(w, "<figcaption>"+html.EscapeString(v.Attribution)+"</figcaption>"); err != nil {
				return err
			}
		}
		_, err := io.WriteString(w, "</figure>\n")
		return err
	}))
	return r
}()

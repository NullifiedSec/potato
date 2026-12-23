// Command site is the initial build-time developer tool.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/NullifiedSec/potato/internal/api"
	"github.com/NullifiedSec/potato/internal/app"
	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/assets"
	"github.com/NullifiedSec/potato/internal/buildcompress"
	"github.com/NullifiedSec/potato/internal/content/compiler"
	"github.com/NullifiedSec/potato/internal/delivery"
	documentation "github.com/NullifiedSec/potato/internal/documentation"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/site/catalog"
	"github.com/a-h/templ"
)

const usage = "usage: site generate [--force] | site graph | site doctor | site openapi | site content [--root DIR] COMMAND (run from project root)"

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--help" || os.Args[1] == "-h" || os.Args[1] == "help") {
		fmt.Println(usage)
		return
	}
	if len(os.Args) == 2 && (os.Args[1] == "graph" || os.Args[1] == "doctor") {
		var err error
		if os.Args[1] == "graph" {
			err = generateGraph(app.Definition(), false, true)
		} else {
			err = doctor(app.Definition())
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "openapi" {
		data, err := api.Spec()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(string(data))
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "content" {
		if err := contentCommand(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) < 2 || len(os.Args) > 3 || os.Args[1] != "generate" || (len(os.Args) == 3 && os.Args[2] != "--force") {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err := generate(app.Definition(), len(os.Args) == 3); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(definition application.Definition, force bool) error {
	return generateGraph(definition, force, false)
}
func generateGraph(definition application.Definition, force, plan bool) error {
	d, err := definition.Freeze()
	if err != nil {
		return err
	}
	if _, err = os.Stat("go.mod"); err != nil {
		return fmt.Errorf("run from project root: %w", err)
	}
	tool, err := toolDigest()
	if err != nil {
		return err
	}
	math, err := compiler.MathFingerprint()
	if err != nil {
		return err
	}
	root, dir, cache := "content/blogs", "internal/site/generated", ".build/article-cache"
	before, err := compiler.Fingerprint(root)
	if err != nil {
		return err
	}
	nodes, err := buildGraph(root, dir, cache, tool, math, d)
	if err != nil {
		return err
	}
	docRoot := "documentation"
	docFP, err := compiler.DocumentationFingerprint(docRoot)
	if err != nil {
		return err
	}
	docPath := filepath.Join(dir, "documentation.json")
	nodes = append(nodes, buildNode{ID: "documentation", Key: digestParts("documentation-v1", tool, math, docFP), Outputs: []string{docPath}, build: func() error {
		artifact, fp, err := compiler.CompileDocumentation(docRoot)
		if err != nil {
			return err
		}
		after, err := compiler.DocumentationFingerprint(docRoot)
		if err != nil || after != docFP || fp != docFP {
			return fmt.Errorf("documentation sources changed during generation")
		}
		actual, err := compiler.MathFingerprint()
		if err != nil || actual != math {
			return fmt.Errorf("math tools changed during documentation generation")
		}
		raw, err := json.Marshal(artifact)
		if err != nil {
			return err
		}
		if len(raw) > documentation.MaxBytes {
			return fmt.Errorf("documentation artifact exceeds size limit")
		}
		return writeAtomic(docPath, raw)
	}})
	var outputs []string
	for _, n := range nodes {
		for _, p := range n.Outputs {
			if filepath.Dir(p) == dir {
				outputs = append(outputs, p)
			}
		}
	}
	if err = validateGeneratedDirectory(dir, outputs); err != nil {
		return err
	}
	state := loadState()
	if force {
		state = make(generationState)
	}
	if plan {
		if err = executeGraph(nodes, state, true); err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(nodes)
	}
	if err = os.MkdirAll(cache, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(cache)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("article cache must be a private directory")
	}
	// Recheck source inputs immediately before publishing the merged bundle.
	for i := range nodes {
		if nodes[i].ID == "content" {
			build := nodes[i].build
			nodes[i].build = func() error {
				after, err := compiler.Fingerprint(root)
				if err != nil || after != before {
					return fmt.Errorf("content changed during generation; retry")
				}
				actual, err := compiler.MathFingerprint()
				if err != nil || actual != math {
					return fmt.Errorf("math tools changed during generation; retry")
				}
				return build()
			}
		}
	}
	if err = executeGraph(nodes, state, false); err != nil {
		return err
	}
	after, err := compiler.Fingerprint(root)
	if err != nil || before != after {
		return fmt.Errorf("content changed during generation; retry")
	}
	actual, err := compiler.MathFingerprint()
	if err != nil || actual != math {
		return fmt.Errorf("math tools changed during generation; retry")
	}
	if after, err := compiler.DocumentationFingerprint(docRoot); err != nil || after != docFP {
		return fmt.Errorf("documentation changed during generation; retry")
	}
	// Keep state only for the current graph. Obsolete cache files are private,
	// intentionally never silently deleted.
	current := make(generationState, len(nodes))
	for _, n := range nodes {
		current[n.ID] = state[n.ID]
	}
	return saveState(current)
}

func generateStatic(dir string, definition application.Definition) error {
	for _, page := range definition.Pages {
		if page.Mode != catalog.SSG {
			continue
		}
		for _, mode := range privacy.Modes() {
			for _, profile := range delivery.Profiles() {
				data, err := renderContext(privacy.WithMode(context.Background(), mode), page.Static(profile))
				if err != nil {
					return err
				}
				if err := writePair(filepath.Join(dir, catalog.PrivacyArtifact(page.ID, profile, mode)), data); err != nil {
					return err
				}
			}
		}
	}
	for name, component := range definition.Fragments {
		data, err := render(component)
		if err != nil {
			return err
		}
		if err := writeAtomic(filepath.Join(dir, catalog.FragmentArtifact(name)), data); err != nil {
			return err
		}
	}
	for _, name := range assets.Names() {
		data := assets.Bytes(name)
		if err := writePair(filepath.Join(dir, name), data); err != nil {
			return err
		}
	}
	return nil
}

func render(c templ.Component) ([]byte, error) {
	return renderContext(context.Background(), c)
}

func renderContext(ctx context.Context, c templ.Component) ([]byte, error) {
	var b bytes.Buffer
	if err := c.Render(ctx, &b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func writePair(path string, data []byte) error {
	gz, br, err := buildcompress.Encode(data)
	if err != nil {
		return err
	}
	if err = writeAtomic(path, data); err != nil {
		return err
	}
	if err = writeAtomic(path+".gz", gz); err != nil {
		return err
	}
	return writeAtomic(path+".br", br)
}

// Do not replace valid generated artifacts on a render/write failure.
// Unchanged bytes retain their timestamps.
func writeAtomic(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".generate-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Chmod(f.Name(), 0644); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

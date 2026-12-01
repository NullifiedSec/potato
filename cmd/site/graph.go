package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/content/compiler"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/site/assets"
)

type buildNode struct {
	ID       string   `json:"id"`
	Key      string   `json:"key"`
	Depends  []string `json:"dependsOn,omitempty"`
	Outputs  []string `json:"outputs"`
	Reusable bool     `json:"reusable"`
	build    func() error
}

func digestParts(parts ...string) string {
	data, _ := json.Marshal(parts)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func buildGraph(root, dir, cache, tool, math string, d application.Definition) ([]buildNode, error) {
	var nodes []buildNode
	dirs, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var deps, keys, paths []string
	for _, entry := range dirs {
		id := entry.Name()
		if !entry.IsDir() {
			return nil, fmt.Errorf("unexpected content entry %q", id)
		}
		fp, err := compiler.ArticleFingerprint(root, id)
		if err != nil {
			return nil, err
		}
		// Validate metadata/slug even when a cached artifact is reusable.
		if _, err = compiler.ArticleLocales(root, id); err != nil {
			return nil, err
		}
		key := digestParts("article-v1", tool, math, fp)
		nodeID := "article:" + id
		path := filepath.Join(cache, digestParts(id)+".json")
		deps = append(deps, nodeID)
		keys = append(keys, key)
		paths = append(paths, path)
		nodes = append(nodes, buildNode{ID: nodeID, Key: key, Outputs: []string{path}, build: func() error {
			before, err := compiler.ArticleFingerprint(root, id)
			if err != nil || before != fp {
				return fmt.Errorf("article changed before compilation: %s", id)
			}
			b, err := compiler.CompileArticle(root, id)
			if err != nil {
				return err
			}
			after, err := compiler.ArticleFingerprint(root, id)
			if err != nil || after != fp {
				return fmt.Errorf("article changed during compilation: %s", id)
			}
			actual, err := compiler.MathFingerprint()
			if err != nil || actual != math {
				return fmt.Errorf("math tools changed during compilation")
			}
			if err = content.NewPackage(b).Validate(); err != nil {
				return err
			}
			raw, err := json.Marshal(b)
			if err != nil {
				return err
			}
			return writePrivate(path, raw)
		}})
	}
	nodes = append(nodes, buildNode{ID: "content", Key: digestParts(append([]string{"merge-v1", tool, math}, keys...)...), Depends: deps, Outputs: []string{filepath.Join(dir, "content.json")}, build: func() error {
		b := content.Bundle{Version: content.BundleVersion, Index: map[string]map[string][]int{}}
		for _, path := range paths {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var part content.Bundle
			if err = json.Unmarshal(raw, &part); err != nil {
				return err
			}
			if err = content.NewPackage(part).Validate(); err != nil {
				return err
			}
			offset := len(b.Entries)
			b.Entries = append(b.Entries, part.Entries...)
			for locale, terms := range part.Index {
				if b.Index[locale] == nil {
					b.Index[locale] = map[string][]int{}
				}
				for term, ids := range terms {
					for _, i := range ids {
						b.Index[locale][term] = append(b.Index[locale][term], offset+i)
					}
				}
			}
		}
		raw, err := json.Marshal(b)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(dir, "content.json"), raw)
	}})
	pair := func(path string) []string { return []string{path, path + ".gz", path + ".br"} }
	for _, page := range d.Pages {
		if page.Mode != application.SSG {
			continue
		}
		for _, mode := range privacy.Modes() {
			for _, profile := range delivery.Profiles() {
				name := application.PrivacyArtifact(page.ID, profile, mode)
				path := filepath.Join(dir, name)
				nodes = append(nodes, buildNode{ID: "page:" + name, Key: digestParts("page-v1", tool, name), Outputs: pair(path), build: func() error {
					raw, err := renderContext(privacy.WithMode(context.Background(), mode), page.Static(profile))
					if err != nil {
						return err
					}
					return writePair(path, raw)
				}})
			}
		}
	}
	names := make([]string, 0, len(d.Fragments))
	for name := range d.Fragments {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(dir, application.FragmentArtifact(name))
		component := d.Fragments[name]
		nodes = append(nodes, buildNode{ID: "fragment:" + name, Key: digestParts("fragment-v1", tool, name), Outputs: []string{path}, build: func() error {
			raw, err := render(component)
			if err != nil {
				return err
			}
			return writeAtomic(path, raw)
		}})
	}
	for _, name := range assets.Names() {
		path := filepath.Join(dir, name)
		raw := assets.Bytes(name)
		nodes = append(nodes, buildNode{ID: "asset:" + name, Key: digestParts("asset-v1", tool, fmt.Sprintf("%x", sha256.Sum256(raw))), Outputs: pair(path), build: func() error { return writePair(path, raw) }})
	}
	return nodes, nil
}
func executeGraph(nodes []buildNode, state generationState, plan bool) error {
	seen := map[string]bool{}
	dirty := map[string]bool{}
	for i := range nodes {
		n := &nodes[i]
		if seen[n.ID] {
			return fmt.Errorf("duplicate graph node %s", n.ID)
		}
		invalid := false
		for _, d := range n.Depends {
			if !seen[d] {
				return fmt.Errorf("missing or unordered dependency %s", d)
			}
			invalid = invalid || dirty[d]
		}
		seen[n.ID] = true
		n.Reusable = !invalid && stageValid(state[n.ID], n.Key, n.Outputs)
		dirty[n.ID] = !n.Reusable
		if plan {
			continue
		}
		if invalid {
			delete(state, n.ID)
		}
		if err := runStage(state, n.ID, n.Key, n.Outputs, n.build); err != nil {
			return err
		}
	}
	return nil
}
func writePrivate(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".article-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

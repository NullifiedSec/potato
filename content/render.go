package content

import (
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/content/compiler"
)

type stagedDoc struct {
	slug        string
	title       string
	description string
	author      string
	body        []byte
}

func compileDocuments(docs []stagedDoc) (map[string]template.HTML, error) {
	out := make(map[string]template.HTML, len(docs))
	if len(docs) == 0 {
		return out, nil
	}
	root, err := os.MkdirTemp("", "potato-content-*")
	if err != nil {
		return nil, fmt.Errorf("content: staging compiler input: %w", err)
	}
	defer os.RemoveAll(root)

	for _, doc := range docs {
		dir := filepath.Join(root, doc.slug)
		if err := os.Mkdir(dir, 0o700); err != nil {
			return nil, fmt.Errorf("content: staging %s: %w", doc.slug, err)
		}
		meta := compiler.Metadata{
			ID:     doc.slug,
			Author: doc.author,
			Status: content.Published,
			Locales: map[string]compiler.LocaleSource{
				"en": {Source: "en.md", Title: doc.title, Description: doc.description},
			},
			Dialect: "gfm",
		}
		raw, err := json.Marshal(meta)
		if err != nil {
			return nil, fmt.Errorf("content: staging %s: %w", doc.slug, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "metadata.json"), raw, 0o600); err != nil {
			return nil, fmt.Errorf("content: staging %s: %w", doc.slug, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "en.md"), doc.body, 0o600); err != nil {
			return nil, fmt.Errorf("content: staging %s: %w", doc.slug, err)
		}
	}

	bundle, err := compiler.Compile(root)
	if err != nil {
		return nil, fmt.Errorf("content: markdown compile: %w", err)
	}
	for _, entry := range bundle.Entries {
		variant, ok := entry.Variants["enhanced"]
		if !ok || len(variant.HTML) == 0 {
			variant, ok = entry.Variants["lightweight"]
		}
		if !ok || len(variant.HTML) == 0 {
			return nil, fmt.Errorf("content: markdown compile: missing HTML for %s", entry.ID)
		}
		body, err := extractArticleHTML(variant.HTML)
		if err != nil {
			return nil, fmt.Errorf("content: markdown compile: %s: %w", entry.ID, err)
		}
		out[entry.ID] = template.HTML(body)
	}
	if len(out) != len(docs) {
		return nil, fmt.Errorf("content: markdown compile: expected %d documents, got %d", len(docs), len(out))
	}
	return out, nil
}

func extractArticleHTML(page []byte) (string, error) {
	html := string(page)
	start := strings.Index(html, "<article>")
	end := strings.LastIndex(html, "</article>")
	if start < 0 || end < 0 || end <= start {
		return "", fmt.Errorf("compiled page missing article body")
	}
	inner := html[start+len("<article>") : end]
	h1 := strings.Index(inner, "</h1>")
	if h1 < 0 {
		return "", fmt.Errorf("compiled page missing article title")
	}
	body := strings.TrimSpace(inner[h1+len("</h1>"):])
	if strings.HasPrefix(body, `<p dir="auto">`) {
		if close := strings.Index(body, "</p>"); close >= 0 {
			body = strings.TrimSpace(body[close+len("</p>"):])
		}
	}
	if strings.Contains(body, "<script") || strings.Contains(body, "javascript:") {
		return "", fmt.Errorf("compiled HTML failed safety check")
	}
	return body, nil
}

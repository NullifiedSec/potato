package views

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/privacy"
	"strings"
	"testing"
)

func TestStructuredDataEscaping(t *testing.T) {
	e := content.Entry{Title: "</script><script>alert(1)</script>", Description: "<img src=x onerror=alert(1)>", Status: content.Published, Indexable: true, Locale: "en"}
	m := Metadata(ArticleContext(context.Background(), e))
	var b bytes.Buffer
	if err := StructuredData(m).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if strings.Count(out, "</script>") != 1 || strings.Count(out, "<script") != 1 || strings.Contains(out, "<img") {
		t.Fatal("markup injection")
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(out, `<script type="application/ld+json">`), "</script>")
	var data map[string]any
	if err := json.Unmarshal([]byte(raw), &data); err != nil || data["headline"] != e.Title {
		t.Fatal("invalid JSON data")
	}
	for _, mode := range []privacy.Mode{privacy.Private, privacy.Strict} {
		if Metadata(ArticleContext(privacy.WithMode(context.Background(), mode), e)).Description != "" {
			t.Fatal("privacy metadata leakage")
		}
	}
}

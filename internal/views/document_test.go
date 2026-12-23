package views

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/NullifiedSec/potato/internal/delivery"
)

func TestDocumentOmitsReferenceDemoNavigation(t *testing.T) {
	var body bytes.Buffer
	if err := Document("Shell", delivery.Terminal, "en").Render(context.Background(), &body); err != nil {
		t.Fatal(err)
	}
	html := body.String()
	for _, needle := range []string{"/demo/ssr", "/demo/hybrid", "/docs"} {
		if strings.Contains(html, needle) {
			t.Fatal("mandatory shell inherited reference navigation", needle, html)
		}
	}
}

func TestReferencePagesOwnDemoAndDocsLinks(t *testing.T) {
	var home bytes.Buffer
	if err := Home(delivery.Terminal).Render(context.Background(), &home); err != nil {
		t.Fatal(err)
	}
	html := home.String()
	for _, needle := range []string{`href="/demo/ssr"`, `href="/demo/hybrid"`, `href="/docs"`} {
		if !strings.Contains(html, needle) {
			t.Fatal("reference home missing opt-in link", needle, html)
		}
	}
}

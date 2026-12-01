package compiler

import (
	"github.com/NullifiedSec/potato/internal/content"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocumentationCompiler(t *testing.T) {
	root := t.TempDir()
	put := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("navigation.json", `{"sections":[{"title":"Guide","pages":[{"id":"intro","title":"Introduction"},{"id":"next","title":"Next"}]}]}`)
	put("intro.md", "UniqueDocTerm [Next](next)\n\n## Heading\n")
	put("next.md", "Next page")
	put("private.md", "UnlistedSecretMarker")
	a, fp, err := CompileDocumentation(root)
	if err != nil {
		t.Fatal(err)
	}
	if actual, err := DocumentationFingerprint(root); err != nil || actual != fp {
		t.Fatal(actual, err)
	}
	put("private.md", "ChangedUnlistedSecretMarker")
	if actual, err := DocumentationFingerprint(root); err != nil || actual != fp {
		t.Fatal("unlisted file affected build", err)
	}
	for k, v := range a.Package.Bundle.Entries[0].Variants {
		prefix := ""
		if strings.HasPrefix(k, "strict-") {
			prefix = "/strict"
		} else if strings.HasPrefix(k, "private-") {
			prefix = "/private"
		}
		body := string(v.HTML)
		if !strings.Contains(body, `href="`+prefix+`/docs/next"`) || strings.Contains(body, "UnlistedSecretMarker") {
			t.Fatal(k)
		}
	}
	if len(a.Package.Bundle.Index["en"]["uniquedocterm"]) != 1 || len(a.Package.Bundle.Index["en"][content.Tokens("UnlistedSecretMarker")[0]]) != 0 {
		t.Fatal("index isolation")
	}
	for _, bad := range []string{"[Broken](missing)", "[Root](/docs/next)", "[Escape](../private)", "[[next|Next]]", "![Image](next)", "<https://example.test>"} {
		put("intro.md", bad)
		if _, _, err := CompileDocumentation(root); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	put("intro.md", "Valid")
	put("navigation.json", `{"sections":[{"title":"Guide","pages":[{"id":"intro","title":"A"},{"id":"intro","title":"B"}]}]}`)
	if _, _, err := CompileDocumentation(root); err == nil {
		t.Fatal("duplicate accepted")
	}
}

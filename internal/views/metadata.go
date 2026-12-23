package views

import (
	"context"
	"encoding/json"
	"time"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/a-h/templ"
)

type metadataKey struct{}
type articleMetadata struct {
	Description string
	jsonLD      string
}

func ArticleContext(ctx context.Context, e content.Entry) context.Context {
	if privacy.FromContext(ctx) != privacy.Standard || e.Description == "" || !e.Indexable || e.Status == content.Unlisted {
		return ctx
	}
	data := map[string]any{"@context": "https://schema.org", "@type": "BlogPosting", "headline": e.Title, "description": e.Description, "inLanguage": e.Locale}
	if e.Author != "" {
		data["author"] = map[string]string{"@type": "Person", "name": e.Author}
	}
	if e.Window.PublishAt != nil {
		data["datePublished"] = e.Window.PublishAt.UTC().Format(time.RFC3339)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		panic(err)
	}
	return context.WithValue(ctx, metadataKey{}, articleMetadata{Description: e.Description, jsonLD: string(raw)})
}
func Metadata(ctx context.Context) articleMetadata {
	m, _ := ctx.Value(metadataKey{}).(articleMetadata)
	return m
}

// json.Marshal escapes <, > and &, preventing a script closing tag in any
// author-supplied string. This is inert JSON data, not executable JavaScript.
func StructuredData(m articleMetadata) templ.Component {
	return templ.Raw(`<script type="application/ld+json">` + m.jsonLD + `</script>`)
}

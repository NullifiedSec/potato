package compiler

import (
	"bytes"
	"context"
	"github.com/a-h/templ"
	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/site/views"
)

func previewDocument(m Metadata, l LocaleSource, locale, dir string, source []byte) ([]byte, error) {
	media := &mediaResolver{responsive: m.ResponsiveImages, base: dir, locale: locale, id: m.ID, assets: make(map[string]content.Media), byName: make(map[string]string)}
	// Also validate graphical rendering, so invalid math cannot sneak through
	// a terminal-only preview and fail later during publishing.
	if _, _, err := markdownMode(source, m.Dialect, media, false, privacy.Strict); err != nil {
		return nil, err
	}
	html, _, err := markdownMode(source, m.Dialect, media, true, privacy.Strict)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err = views.Article(delivery.Terminal, locale, content.LabelsFor(locale), l.Title, m.Author, templ.Raw(string(html))).Render(privacy.WithMode(context.Background(), privacy.Strict), &b)
	return b.Bytes(), err
}

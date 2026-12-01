package compiler

import (
	"fmt"
	"html"
	"path/filepath"

	"github.com/NullifiedSec/potato/internal/content"
	"github.com/NullifiedSec/potato/internal/privacy"
)

// ProtectedPreview builds a self-contained terminal document. It deliberately
// omits site navigation and assets; there is no public article route.
func ProtectedPreview(root, id, locale string) ([]byte, error) {
	m, err := ReadArticle(root, id)
	if err != nil {
		return nil, err
	}
	l, ok := m.Locales[locale]
	if !ok {
		return nil, fmt.Errorf("translation not found")
	}
	dir, err := articleDir(root, id)
	if err != nil {
		return nil, err
	}
	source, err := readRegular(filepath.Join(dir, l.Source))
	if err != nil {
		return nil, err
	}
	media := &mediaResolver{responsive: m.ResponsiveImages, base: dir, locale: locale, id: m.ID, assets: map[string]content.Media{}, byName: map[string]string{}}
	if _, _, err = markdownMode(source, m.Dialect, media, false, privacy.Strict); err != nil {
		return nil, err
	}
	fragment, _, err := markdownMode(source, m.Dialect, media, true, privacy.Strict)
	if err != nil {
		return nil, err
	}
	label := "Private preview — not a publication"
	switch locale {
	case "bn":
		label = "ব্যক্তিগত পূর্বরূপ — প্রকাশিত নয়"
	case "ar":
		label = "معاينة خاصة — ليست منشورة"
	}
	// All dynamic plain text is escaped; fragment is the same trusted
	// compiler-rendered terminal HTML used by the ordinary preview.
	return []byte(fmt.Sprintf("<!doctype html><html lang=\"%s\" dir=\"%s\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><meta name=\"robots\" content=\"noindex,nofollow,noarchive\"><title>%s</title></head><body><main><p>%s</p><article><h1>%s</h1><p dir=\"auto\">%s</p>%s</article></main></body></html>", locale, content.Direction(locale), html.EscapeString(l.Title), html.EscapeString(label), html.EscapeString(l.Title), html.EscapeString(m.Author), fragment)), nil
}

// Package content compiles Markdown documents with frontmatter into a
// queryable collection for external Potato applications.
//
// LoadFS reads .md files from an fs.FS such as embed.FS or os.DirFS.
// Each document must begin with YAML-like frontmatter delimited by ---.
// Drafts are omitted unless IncludeDrafts is passed. List returns
// published documents newest-first, with a deterministic slug then locale
// tie-break.
//
// Slugs are unique per locale, so en/post.md and fr/post.md may share
// "post". ByLocaleSlug(locale, slug) returns the exact match.
// BySlug(slug) returns the only match when the slug is unique; when
// several locales share it, BySlug prefers locale "en" and otherwise
// returns the lexicographically first locale.
//
// HTML is produced by Potato's internal Markdown compiler: raw HTML is
// omitted and dangerous link URLs are dropped. Literal "javascript:" in
// prose or code is kept. The public types do not expose internal
// packages. Callers receive defensive copies of slices.
//
// This package is the public content compiler surface. The reference
// site engine under cmd/site remains a separate developer tool.
package content

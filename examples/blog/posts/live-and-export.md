---
title: Serve live HTML or export it
slug: live-and-export
date: 2026-11-22
summary: Use the same templ views for request-time rendering and a static directory of HTML plus gzip sidecars.
tags:
  - ssg
  - templ
  - potato
---
A blog often needs two delivery modes. During writing you want a live server that 404s unknown slugs and answers `/api/posts`. For a CDN you want files on disk.

Potato's public `App` renders `templ` on each request. `ssg.New` packs those same components once, stores identity HTML and a gzip representation, and `Bundle.WriteDir` writes `index.html` plus `.gz` sidecars.

```go
site := ssg.New()
_ = site.Page("/", Index(posts.List(), cssURL))
for _, doc := range posts.List() {
	_ = site.Page("/posts/"+doc.Slug, Post(doc, cssURL))
}
packed, err := site.Build(context.Background())
if err != nil {
	return err
}
return packed.WriteDir(dir)
```

Missing posts stay a live-server concern: `potato.NotFound` plus `potato.WriteError` negotiate JSON or HTML from `Accept`. The export path only writes published documents that already compiled.

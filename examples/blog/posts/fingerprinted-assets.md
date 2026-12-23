---
title: Fingerprinted CSS without a bundler
slug: fingerprinted-assets
date: 2026-12-08
summary: Hash static files at process start and serve immutable URLs from the same binary that renders HTML.
tags:
  - assets
  - cache
  - go
---
Cache busting usually means a content hash in the filename. Front-end toolchains compute that hash during a Node build. Potato's `assets` package does it when the process starts.

`assets.New` walks an `fs.FS`, hashes every regular file with SHA-256, and publishes a URL such as `/assets/style.<hash>.css`. The layout asks `Bundle.URL("style.css")` for that path, so a stylesheet edit changes the URL automatically.

Successful GET and HEAD responses carry a strong ETag and `Cache-Control: public, max-age=31536000, immutable`. Unknown names, including the unhashed `/assets/style.css`, return 404 unless unhashed serving is enabled.

Mount the bundle on the Potato app with a catch-all GET route:

```go
app.Handle(potato.Route{
	ID:      "assets",
	Method:  http.MethodGet,
	Pattern: "/assets/{path...}",
	Handler: bundle.Handler().ServeHTTP,
})
```

The default Content-Security-Policy already allows `style-src 'self'`, so the fingerprinted stylesheet loads without relaxing headers.

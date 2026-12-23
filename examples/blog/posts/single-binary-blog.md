---
title: A blog that ships as one binary
slug: single-binary-blog
date: 2026-12-18
summary: Compile Markdown, templates, and CSS into a Go executable with no Node toolchain at runtime.
tags:
  - go
  - ssg
  - potato
---
Most static-site stacks split the work: a JavaScript bundler writes hashed assets, a separate generator writes HTML, and a reverse proxy stitches the two together. Potato keeps that pipeline inside one Go module.

This example embeds Markdown posts, compiles them with `content.LoadFS`, fingerprints `style.css` with `assets.New`, and renders pages with `templ`. The live server and the optional `--export-dir` packer share the same views, so the HTML you debug locally is the HTML you can write to disk.

```go
posts, err := content.LoadFS(postFiles)
if err != nil {
	return err
}
bundle, err := assets.New(assetFiles, assets.WithSubDir("assets"))
```

There is no `package.json`, no watch process, and no second language runtime. `go run ./examples/blog` is the whole development loop.

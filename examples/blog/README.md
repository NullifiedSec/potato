# Potato blog example

A complete server-rendered blog in one Go binary. Markdown posts, a fingerprinted stylesheet, `templ` views, JSON, and an optional static export all use Potato's public packages. There is no Node or JavaScript build step.

```sh
go run ./examples/blog
```

Then open `http://127.0.0.1:8080/` or:

```sh
curl -sS http://127.0.0.1:8080/
curl -sS http://127.0.0.1:8080/posts/single-binary-blog
curl -sS -H 'Accept: application/json' http://127.0.0.1:8080/api/posts
curl -sS http://127.0.0.1:8080/healthz
```

Pack the same pages to disk:

```sh
go run ./examples/blog --export-dir ./dist
```

That writes `index.html`, one directory per post, and gzip sidecars. After editing `views.templ`, regenerate with the pinned templ version:

```sh
go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate
```

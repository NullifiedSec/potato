Potato is a Go-native web engine that separates the build-time work from the request-time work. This documentation is its first self-hosted application.

## What it does

- Static, server-rendered and hybrid pages through native templ components.
- Immutable compressed article representations, optional packed file-backed content and bounded search.
- Explicit presentation and privacy modes, with no mandatory browser JavaScript.
- Locale-aware publication, translation holds and local authenticated previews.

```mermaid
flowchart TD
Source[Markdown and metadata] --> Compiler[Potato compiler]
Compiler --> Package[Immutable artifact]
Package --> Server[Native Go server]
Server --> Client[Browser or terminal]
```

Start with the [quickstart](quickstart), or explore the [rendering contract](rendering).

```potato-callout
{"kind":"note","title":"Scope","body":"The generic ingress and local qualification tests are not a certification of production Caddy, Cloudflare or public TLS behavior."}
```

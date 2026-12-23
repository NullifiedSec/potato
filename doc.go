// Package potato is the public, importable Potato web framework API.
//
// External modules construct an App, register templ pages and explicit
// routes, then serve through Handler for tests or Server for a real
// listener. Implementation details remain under internal/. The default
// cmd/server and cmd/site tools continue to run the bundled site engine.
//
// Pages are GET/HEAD and bodyless. Parameterized paths use Go ServeMux
// wildcards such as /hello/{name} and /files/{path...}. Mutating methods
// require an explicit body bound, no-store caching, privacy-scope
// enforcement, and same-origin CSRF checks.
package potato

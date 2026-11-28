# REST API v1

Opt-in read-only metadata API. Set apiEnabled:true in local server JSON configuration; default and deployment templates remain disabled. Example: {"listen":"127.0.0.1:8080","apiEnabled":true}. No write methods, auth, CORS permission, database, streaming or WebSockets.

GET and HEAD operations:
- /api/v1/locales: array of code, name, direction.
- /api/v1/{locale}/articles: discoverable article metadata. limit default 20, range 1–50; offset default 0, range 0–10000.
- /api/v1/{locale}/articles/{id}: visible article metadata, including unlisted/noindex by direct ID (not confidential). Missing, draft, future, expired and untranslated articles return 404.
- /api/v1/{locale}/search?q=...: locale-aware exact-word AND search over first 50 matches, same pagination. q requires valid UTF-8, 1–256 bytes and 1–12 normalized terms.
- /api/v1/openapi.json: generated OpenAPI 3.1 document. CLI export: go run ./cmd/site openapi > .build/openapi-v1.json.

All data endpoints share the same active content bundle and request-time publication gate as HTML delivery. Explicit locale path, no implicit translation. Article fields: id, locale, title, url, optional description, author, publishedAt (UTC). No raw compiled HTML, media bytes, index or internal publication window. List/search use Searchable, excluding unlisted/noindex. Stable build order, offset pagination over current visibility (not a snapshot cursor). A next URL is emitted if more results exist and retains the privacy prefix and search parameters. Do not place secrets in search queries.

Unknown/repeated/invalid query parameters are rejected. GET/HEAD bodies, oversized targets and malformed paths use existing policy. Application errors use RFC 9457 application/problem+json with about:blank, title, status, and safe detail; no user input echo, stack, or request identifier. 405 includes Allow. 406 for an unacceptable identity encoding is empty; API JSON is identity-only initially. Accept media type is not negotiated; the endpoint contract fixes JSON. HTTP parser errors before middleware and disabled API 404 are outside the API problem contract. HEAD has no body. All API responses are no-store/noindex, with no cookie or CORS headers. Public read-only content does not require credentials; production exposure requires explicit operator approval.

## Optional Scalar developer reference

Run make scalar-tools. It fetches pinned @scalar/api-reference 1.83.0 npm tarball, verifies SHA-512 against the recorded package integrity, extracts only its standalone browser JS (4,654,135 bytes) into .build/scalar/standalone-1.83.0.js, verifies identical existing bytes on repeat, and prints SHA-256. No npm lifecycle scripts. Scalar is not embedded in the binary and not required to build/serve the engine.

To enable, use the absolute scalarBundle path and scalarSHA256 printed by the command, apiEnabled:true, a numeric loopback listen address, and no publicOrigin. Open /api/v1/docs on that local instance. This is an operator-configured local developer UI, not an authentication boundary: never expose this listener through a public reverse proxy. Private/strict namespaces reject UI and JS routes, but raw OpenAPI remains available. UI CSP permits only same-origin scripts and connections, inline styles for Scalar, local/data images and fonts, and denies forms and frames. The normal site CSP is unchanged. Telemetry, Agent, auth/client selection persistence, default fonts, third-party proxy, test request button and developer tools are disabled in configuration. Browser storage/network behavior has not been exhaustively audited; do not use this developer UI as strict mode. Source: https://scalar.com/products/api-references/configuration

Registry defines operation paths, parameters and dispatch alongside generated OpenAPI; public schemas explicitly describe DTOs. Actual browser rendering and HTTP tested; client code generation, request fuzzing, sustained API-specific POTATOTEST++ load, authenticated write contracts and streaming remain pending.

## Independent qualification (milestone 44)

Developer-only tools/api/qualify.py and pinned version list in
tools/api/requirements.txt. Install into a private virtual environment,
not the production runtime. The official dated OpenAPI 3.1 document
schema is retrieved from https://spec.openapis.org/oas/3.1/schema/2022-10-07
and pinned by SHA-256
da01ba28852cac0de53893797cb8d1942bc3b05084f526dcc216717dec314ed0.

    mkdir -p .build/api-tools
    python3 -m venv .build/api-tools/venv
    .build/api-tools/venv/bin/python -m pip install -r tools/api/requirements.txt
    curl --fail --location --proto '=https' https://spec.openapis.org/oas/3.1/schema/2022-10-07 -o .build/api-tools/schema.json
    go run ./cmd/site openapi > .build/api-tools/openapi.json
    .build/api-tools/venv/bin/python -B tools/api/qualify.py EXISTING_SERVER_BINARY .build/api-tools/openapi.json .build/api-tools/schema.json .build/api-qualification-new

Run with a trusted existing executable and new output directory. The
harness uses openapi-spec-validator 0.7.2 and jsonschema 4.26.0
Draft202012Validator to validate the document, checks invalid document
and DTO negative controls, and runs a bounded loopback HTTP matrix.
All 60 checks passed across standard/private/strict namespaces: 39
JSON response bodies validated against declared component schemas,
plus HEAD/406 empty-body checks and served spec equivalence. No-store,
noindex, response media types and scoped links checked. Process and port
cleaned up. An initial Ajv 8.20.0 run reported dynamic-reference-related
schema errors; retained evidence validator/ajv-initial.json. Both Python
validators accepted the unchanged document; exact cause of Ajv discrepancy
not established. This does not certify all OpenAPI clients, request
semantics, schema constraints beyond declared fields, or all error paths.
Version pins are not artifact-hash-locked wheels; no dependency audit
of the developer environment was performed. Evidence .build/publication-003/.

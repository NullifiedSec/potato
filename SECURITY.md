# Security

Potato is pre-`v0.1.0`. The public module and the bundled reference site are under active development. This document is the vulnerability-reporting contact for the public repository. The engine threat model, implemented controls, and local qualification commands live in [docs/SECURITY.md](docs/SECURITY.md).

## Reporting a vulnerability

Report suspected vulnerabilities privately. Do not open a public GitHub issue, pull request, or discussion for an unfixed security problem.

Preferred channel: [GitHub private vulnerability reporting](https://github.com/NullifiedSec/potato/security/advisories/new) for `NullifiedSec/potato`.

Include:

- Affected commit or branch
- Whether the issue is in the public `potato` API, the bundled site engine, or developer tooling
- Reproduction steps against a local loopback instance
- Impact you observed
- Any suggested fix, if you have one

You should receive an acknowledgement from the maintainers. Please give them time to investigate before any public disclosure.

## Scope

In scope:

- The importable packages `github.com/NullifiedSec/potato`, `delivery`, `privacy`, and `strictjson`
- The bundled `cmd/server` and `cmd/site` tools
- Request policy, admission, privacy namespaces, and default headers

Out of scope for this reporting channel:

- Findings that require a compromised host, reverse proxy, or operator config the project does not ship as a production default
- Denial of service that only exceeds documented bounds (64 in-flight handlers, 128 accepted sockets, request-target and body caps) without bypassing those bounds
- Issues in third-party services you deploy in front of Potato

No production deployment of this repository is claimed. Loopback is the default listener.

## Safe testing

Run qualification against a local instance you control. Do not scan or load-test hosts you do not own. Start with:

```sh
go test -race ./...
go vet ./...
```

Further engine checks are listed in [docs/SECURITY.md](docs/SECURITY.md).

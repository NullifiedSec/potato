# Rich Markdown

Set the article metadata dialect to `rich` to opt in. CommonMark, GFM and extended retain their earlier interpretation. Additional extra, academic and declarative mdx profiles are described below. This is not full Markdown Extra, MultiMarkdown, Pandoc, Obsidian or upstream executable MDX compatibility.

## Build tool

Run `make math-tools` on a new build machine before generation. KaTeX 0.19.1 is pinned by tools/math/package-lock.json; npm lifecycle scripts are disabled. Node and npm are build-only. Generation currently requires these tools even when there are no math blocks. The content fingerprint includes the lockfile, actual loaded KaTeX JavaScript, Node version and path; the generator executable covers the embedded renderer script.

## Syntax

An empty `potato-toc` fence inserts a flat ordered list linking to generated heading IDs. Duplicate headings use Goldmark's distinct IDs.

```math
\sum_{i=1}^n i = \frac{n(n+1)}{2}
```

Display math is rendered as native MathML; terminal output displays escaped TeX. KaTeX trust is disabled; strict errors, 4096-byte input, 3-second invocation deadline, 64 MiB Node old-space (not process RAM sandbox), expansion/size limits and 128 KiB output cap apply. MathML is reconstructed from an XML element/attribute allowlist: no arbitrary HTML, links, events, style or annotation-xml. Unsupported output fails compilation. Inline math uses explicit LaTeX delimiters in rich Markdown, for example \(x^2+1\). Currency dollar signs are not interpreted as math. Older graphical browser fallback remains pending.

```potato-callout
{"kind":"tip","title":"Praise the potato","body":"No browser JavaScript required."}
```

```potato-details
{"title":"How it works","body":"The terminal profile displays all details."}
```

```potato-benchmark
{"title":"Illustrative data, not a measurement","rows":[{"label":"Example metric","value":"0 B"}]}
```

```potato-flow
{"title":"Build pipeline","steps":["Markdown","Compile","Compress","Serve"]}
```

These typed JSON components allow only bounded plain-text fields, not nested Markdown or arbitrary markup. Callout kinds are note, tip, warning. Details use native details/summary or expanded text in terminal mode. Benchmarks are author-provided values, rendered as semantic tables. Flow diagrams are limited to two to eight short labels in a vertical sequence; fixed SVG geometry and escaped labels, no raw SVG or external renderer. The caption and ordered list remain visible across profiles. SVG is decorative to assistive technology. Unknown potato-* fences and unknown JSON fields fail in the rich dialect.

Reference article: `/en/blog/rich-fixture` (including private/strict variants). Component text participates in search. No mandatory JavaScript, KaTeX stylesheet or remote resources. Full upstream Mermaid/Graphviz/PlantUML and MDX compatibility, broader dialect coverage and full accessibility qualification remain pending.

## Inline math and branching diagrams (milestone 31)

Rich Markdown accepts explicit single-line LaTeX inline delimiters, e.g.
`\(\frac{x^2}{2}\)`. Code spans and escaped openings are not parsed
as math; dollar signs are ordinary text. The parser scans at most 4100
bytes for a closing delimiter; unmatched/oversized delimiters remain
ordinary Markdown. Matched formula input is limited to 4096 bytes, with
a maximum of 32 inline formulas per rendered article. Graphical output
uses the same bounded KaTeX/MathML pipeline with displayMode=false;
terminal output is escaped TeX in a code span. Untrusted KaTeX commands
may reject or render as inert text, never active links. Formula rendering
still invokes the build-time tool; no formula worker pool or shared cache
was introduced.

```potato-graph
{"title":"Build pipeline","nodes":[{"id":"A","label":"Source"},{"id":"B","label":"Compile"},{"id":"C","label":"Validate"}],"edges":[{"from":"A","to":"B"},{"from":"A","to":"C"}]}
```

```mermaid
flowchart TD
A[Source] --> B[Compile]
A --> C[Validate]
```

The Mermaid fence is a deliberately restricted parser, not Mermaid.js.
Only flowchart TD or graph TD, standalone ID[label] definitions, and
single directed ID --> ID edges with optional bracketed labels are
accepted. Conflicting definitions, unknown statements, self-edges,
duplicate edges, malformed IDs and excessive sizes reject. Unsupported
Mermaid syntax does not silently execute or fall back to external rendering.
Two to eight nodes, one to twelve edges, labels of at most 28 runes and
8 KiB source. Graph geometry is fixed and calculated by the compiler;
labels are escaped. The textual node and edge lists remain visible in
every profile. The graph layout is intentionally basic and can have
crossing lines; this is not a general layout solver. Component labels
participate in the existing search index. JSON rich components now reject
ambiguous duplicate keys through strictjson.

No change to existing CommonMark/GFM/extended interpretation. Full
dialect expansion and graphical/accessibility qualification are outstanding.

## Advanced authoring (milestones 33–36)

Citations: use [@key] in prose and one potato-references fence containing
a JSON array, for example:

~~~potato-references
[{"id":"research","title":"Example paper","author":"Example author","year":"2026","url":"https://example.org/paper"}]
~~~

References are numbered in array order, not first-use order. Repeated
citations link to the same local anchor. Maximum 32 references and 8 KiB
bibliography; unique ASCII IDs, bounded plain text, optional HTTPS URL
with no credentials, no link fetch or metadata inference. Undefined IDs,
duplicate bibliographies/IDs, ambiguous JSON and heading collisions with
the reserved potato-ref- anchor namespace fail compilation. Titles and
authors participate in search. This is not CSL, BibTeX, Pandoc citeproc
or source authenticity verification. Code spans remain literal.

Wikilinks: [[article-slug]], [[article-slug|Label]], and
[[bn:article-slug|Label]] link to canonical article paths in the current
or explicit locale. The active privacy prefix is retained. Labels are
escaped plain text, not nested Markdown. Only canonical lowercase slugs
and known locale IDs are recognized, single-line bounded parsing; invalid
syntax falls back to ordinary Markdown. Nested references inside ordinary
links/images are rejected if parsed. Targets are author-provided, not
resolved from title or private metadata; dangling links are allowed.
Normal publication checks control access, so linking to a draft does
not publish it. No backlink graph, transclusion or automatic link repair.

Nested TOC: place the word nested inside a potato-toc fence. The nearest
preceding lower-level heading becomes the parent, even if heading levels
are skipped. The empty fence retains its original flat behavior.
Semantic HTML lists work in terminal and graphical profiles.

Component registry: internal/content/compiler/components.go contains a
trusted compile-time registry and generic typedComponent constructor.
A registration pairs a strict JSON schema, validator, index-text callback
and renderer. Duplicate/invalid/reserved names reject. Add registrations
at construction; do not mutate the registry during compilation.
The four prior JSON components use this same contract. Example:

~~~potato-quote
{"text":"Progress, not show.","attribution":"Example"}
~~~

Authors cannot load executable code; component developers are trusted
Go code and must escape untrusted values. No external SDK, dynamic
plugins, arbitrary MDX execution or runtime compiler dependencies.

Verification: focused tests for all privacy modes and terminal/graphical
rendering, nested/skipped headings, repeated/missing citations, unsafe
URLs, duplicate keys, reserved anchors and registry names; 36 generated
files, OpenAPI, routes and server executable unchanged. A new packed
Bengali fixture passed nine live HTTP checks across three privacy modes:
same-locale links, bibliography and no-store; linked draft stays 404;
registered component text searchable. Full Go race tests, vet, module
verification and 38 live rejection checks/socket saturation/recovery
passed. Evidence .build/authoring-001/. No browser or throughput rerun,
no new dependencies or deployment.

## Additional dialect profiles and declarative MDX (milestones 37–39)

Metadata dialect extra uses CommonMark plus tables, footnotes and
definition lists; it does not imply complete PHP Markdown Extra.
Academic uses those extensions plus the engine's rich components, math,
citations, wikilinks and diagram syntax. Neither profile applies GFM
strikethrough/tasks or typographic substitutions. Existing profiles are
unchanged. This is an explicitly defined compatibility matrix, not a
general Pandoc/Markdown Extra importer.

### Graphviz DOT subset

~~~dot
digraph Pipeline {
A [label="Source"];
B [label="Compile"];
A -> B;
}
~~~

Also accepted as a graphviz fence. One statement per line, optional
trailing semicolon; optional ASCII graph name, ASCII node IDs, explicit
quoted plain-text labels or implicit nodes, single directed edges.
The same graph limits apply: 8 KiB, 2–8 nodes, 1–12 edges, at most
28 runes per label. Duplicate/self edges, conflicting labels, arbitrary
attributes, HTML labels, external images and unsupported statements
reject. The existing native graph renderer produces escaped SVG and
a visible node/edge list; no dot executable or layout engine invoked.

### PlantUML sequence subset

~~~plantuml
@startuml
participant "Web client" as C
participant Server
C -> Server: Request
Server --> C: Reply
@enduml
~~~

Declare 2–6 participants before messages, up to 16 directed messages
(ordinary or dashed arrows), no self-message, 8 KiB source, 20-rune
participant labels, 40-rune message labels. Includes, macros, arbitrary
directives, class diagrams and other unsupported syntax reject. Fixed
lifelines and arrows are rendered natively with escaped labels; terminal
and assistive technologies retain the visible ordered message list.
All labels participate in search. No Java or PlantUML process invoked.

### Declarative MDX path

Set dialect to mdx and use the canonical locale.mdx source filename in
metadata. Existing other dialects still require locale.md. Translation
scaffolding honors the chosen dialect. Draft bodies remain excluded,
and normal publication, source fingerprint, preview, package validation
and privacy rules apply.

Use standalone self-closing registered components, with quoted string
attributes or a single explicit JSON-object props attribute:

    <PotatoQuote text="A quotation" attribution="Author" />
    <PotatoBenchmark props={{"title":"Metrics","rows":[{"label":"RAM","value":"64 MiB"}]}} />

PascalCase maps to the trusted compile-time potato-* registry; strict
JSON and existing typed validation/index/render callbacks are reused.
Components work alongside rich Markdown. No JavaScript parser, eval,
module loading, imports, arbitrary expressions, spread attributes,
arbitrary HTML, nested JSX children or inline JSX execution. Unsupported
component syntax fails; raw HTML is rejected in this profile; code
fences/spans remain literal. Literal braces in ordinary prose should be
escaped or placed in code. This is a declarative MDX-compatible subset,
not the upstream MDX compiler, React support or a sandbox for arbitrary
JavaScript. It is intentionally static and adds no runtime dependencies.
Full upstream compatibility remains pending, not silently approximated.

### Verification

Focused tests cover DOT/sequence syntax, escaped labels and forbidden
directives, profile features, declarative component string/JSON props,
invalid/unknown tags, duplicate props, executable syntax rejection,
canonical MDX source and translation lifecycle. A real packed MDX fixture
with DOT and PlantUML passed 15 local HTTP checks across all three privacy
modes and nine privacy/profile variants; terminal contains no SVG and
component/sequence labels are searchable. Go race tests, vet, module
integrity, 38 live rejection checks, socket saturation and recovery
passed. All 36 existing generated artifacts, OpenAPI, route inventory
and production binary bytes unchanged. Evidence .build/dialects-001/.
No browser/throughput rerun, new dependency or deployment.

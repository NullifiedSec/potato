These examples are rendered by the actual rich Markdown component registry, not by a separate frontend or screenshots.

## Callout

```potato-callout
{"kind":"tip","title":"Native rendering","body":"The callout is semantic HTML and remains readable without CSS."}
```

## Details

```potato-details
{"title":"Why no mandatory JavaScript?","body":"The browser receives semantic HTML. Native details elements expand without a client framework."}
```

## Table

| Component | Terminal | Graphical |
| --- | --- | --- |
| Callout | Text | Styled text |
| Details | Expanded text | Native disclosure |
| Diagram | Ordered text | SVG plus text |

## Diagram

```mermaid
flowchart TD
Input[Typed component] --> Output[Semantic HTML]
```

## Code

```go
type Page struct {
    Title string
    Body  string
}
```

The graphical profile uses Chroma syntax highlighting; terminal mode retains readable code.

package content

import (
	"html"
	"strings"
	"unicode"
)

var urlAttributes = []string{"href", "src", "action", "formaction", "xlink:href"}

func compiledHTMLUnsafe(body string) bool {
	if strings.Contains(strings.ToLower(body), "<script") {
		return true
	}
	return hasDangerousURLAttr(body)
}

func hasDangerousURLAttr(htmlBody string) bool {
	lower := strings.ToLower(htmlBody)
	for i := 0; i < len(lower); {
		_, nameEnd, ok := nextURLAttribute(lower, i)
		if !ok {
			return false
		}
		value, next, found := attributeValue(htmlBody, nameEnd)
		if found && dangerousURL(value) {
			return true
		}
		if next <= i {
			i++
			continue
		}
		i = next
	}
	return false
}

func nextURLAttribute(lower string, start int) (string, int, bool) {
	best := -1
	bestName := ""
	bestEnd := 0
	for _, name := range urlAttributes {
		from := start
		for {
			idx := strings.Index(lower[from:], name)
			if idx < 0 {
				break
			}
			pos := from + idx
			end := pos + len(name)
			if attributeNameBoundary(lower, pos, end) {
				if best < 0 || pos < best {
					best = pos
					bestName = name
					bestEnd = end
				}
				break
			}
			from = pos + 1
		}
	}
	if best < 0 {
		return "", 0, false
	}
	return bestName, bestEnd, true
}

func attributeNameBoundary(lower string, start, end int) bool {
	if start > 0 {
		prev := lower[start-1]
		if isAttrNameChar(prev) {
			return false
		}
	}
	i := end
	for i < len(lower) && isHTMLSpace(lower[i]) {
		i++
	}
	return i < len(lower) && lower[i] == '='
}

func attributeValue(htmlBody string, nameEnd int) (string, int, bool) {
	i := nameEnd
	for i < len(htmlBody) && isHTMLSpace(htmlBody[i]) {
		i++
	}
	if i >= len(htmlBody) || htmlBody[i] != '=' {
		return "", nameEnd, false
	}
	i++
	for i < len(htmlBody) && isHTMLSpace(htmlBody[i]) {
		i++
	}
	if i >= len(htmlBody) {
		return "", len(htmlBody), false
	}
	switch htmlBody[i] {
	case '"', '\'':
		quote := htmlBody[i]
		i++
		start := i
		for i < len(htmlBody) && htmlBody[i] != quote {
			i++
		}
		value := htmlBody[start:i]
		if i < len(htmlBody) {
			i++
		}
		return value, i, true
	default:
		start := i
		for i < len(htmlBody) && !isHTMLSpace(htmlBody[i]) && htmlBody[i] != '>' {
			i++
		}
		return htmlBody[start:i], i, true
	}
}

func dangerousURL(raw string) bool {
	value := html.UnescapeString(raw)
	scheme, ok := urlScheme(value)
	if !ok {
		return false
	}
	switch scheme {
	case "javascript", "vbscript", "data":
		return true
	default:
		return false
	}
}

func urlScheme(value string) (string, bool) {
	var b strings.Builder
	for _, r := range value {
		if r == ':' {
			if b.Len() == 0 {
				return "", false
			}
			return b.String(), true
		}
		if unicode.IsSpace(r) || r < 0x20 || r == 0x7f {
			continue
		}
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '+' || r == '-' || r == '.' {
			b.WriteRune(r)
			continue
		}
		return "", false
	}
	return "", false
}

func isAttrNameChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == ':'
}

func isHTMLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

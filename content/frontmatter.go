package content

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/NullifiedSec/potato/strictjson"
)

func splitFrontmatter(source []byte) (map[string]any, []byte, error) {
	source = bytes.ReplaceAll(source, []byte("\r\n"), []byte("\n"))
	source = bytes.TrimPrefix(source, []byte{0xEF, 0xBB, 0xBF})
	first, rest, ok := cutLine(source)
	if !ok || strings.TrimSpace(string(first)) != "---" {
		return nil, nil, fmt.Errorf("malformed frontmatter: missing opening ---")
	}
	var block []byte
	closed := false
	for rest != nil {
		line, next, has := cutLine(rest)
		if !has && len(line) == 0 {
			break
		}
		if strings.TrimSpace(string(line)) == "---" {
			rest = next
			closed = true
			break
		}
		if len(block) > 0 {
			block = append(block, '\n')
		}
		block = append(block, line...)
		if next == nil {
			rest = nil
			break
		}
		rest = next
	}
	if !closed {
		return nil, nil, fmt.Errorf("malformed frontmatter: missing closing ---")
	}
	meta, err := parseFrontmatter(block)
	if err != nil {
		return nil, nil, err
	}
	return meta, rest, nil
}

func cutLine(b []byte) (line, rest []byte, ok bool) {
	i := bytes.IndexByte(b, '\n')
	if i < 0 {
		return b, nil, len(b) > 0
	}
	return b[:i], b[i+1:], true
}

func parseFrontmatter(block []byte) (map[string]any, error) {
	trimmed := bytes.TrimSpace(block)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("malformed frontmatter: empty block")
	}
	if trimmed[0] == '{' {
		var m map[string]any
		if err := strictjson.Decode(trimmed, &m); err != nil {
			return nil, fmt.Errorf("malformed frontmatter: %w", err)
		}
		return m, nil
	}
	return parseYAMLSubset(string(block))
}

func parseYAMLSubset(block string) (map[string]any, error) {
	out := make(map[string]any)
	lines := strings.Split(block, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			return nil, fmt.Errorf("malformed frontmatter: unexpected indented line")
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			return nil, fmt.Errorf("malformed frontmatter: expected key: value")
		}
		key = strings.TrimSpace(key)
		if err := validMetaKey(key); err != nil {
			return nil, err
		}
		if _, exists := out[key]; exists {
			return nil, fmt.Errorf("malformed frontmatter: duplicate key %q", key)
		}
		value = strings.TrimSpace(value)
		if value == "" {
			items, next, err := parseYAMLList(lines, i+1)
			if err != nil {
				return nil, err
			}
			if next == i+1 {
				out[key] = ""
				continue
			}
			out[key] = items
			i = next - 1
			continue
		}
		parsed, err := parseYAMLValue(value)
		if err != nil {
			return nil, err
		}
		out[key] = parsed
	}
	return out, nil
}

func parseYAMLList(lines []string, start int) ([]string, int, error) {
	var items []string
	i := start
	for i < len(lines) {
		line := lines[i]
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			i++
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			break
		}
		if !strings.HasPrefix(trim, "- ") && trim != "-" {
			return nil, start, fmt.Errorf("malformed frontmatter: expected list item")
		}
		item := strings.TrimSpace(strings.TrimPrefix(trim, "-"))
		parsed, err := parseYAMLValue(item)
		if err != nil {
			return nil, start, err
		}
		s, ok := parsed.(string)
		if !ok {
			s = fmt.Sprint(parsed)
		}
		if s == "" {
			return nil, start, fmt.Errorf("malformed frontmatter: empty list item")
		}
		items = append(items, s)
		i++
	}
	return items, i, nil
}

func parseYAMLValue(value string) (any, error) {
	if value == "" {
		return "", nil
	}
	if strings.HasPrefix(value, "[") {
		return parseInlineList(value)
	}
	if value[0] == '"' || value[0] == '\'' {
		s, err := unquote(value)
		if err != nil {
			return nil, err
		}
		return s, nil
	}
	if i := strings.Index(value, " #"); i >= 0 {
		value = strings.TrimSpace(value[:i])
	}
	switch strings.ToLower(value) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return value, nil
}

func parseInlineList(value string) ([]string, error) {
	if !strings.HasSuffix(value, "]") {
		return nil, fmt.Errorf("malformed frontmatter: unterminated list")
	}
	inner := strings.TrimSpace(value[1 : len(value)-1])
	if inner == "" {
		return []string{}, nil
	}
	var items []string
	var b strings.Builder
	quote := rune(0)
	escape := false
	flush := func() error {
		item := strings.TrimSpace(b.String())
		b.Reset()
		if item == "" {
			return fmt.Errorf("malformed frontmatter: empty list item")
		}
		parsed, err := parseYAMLValue(item)
		if err != nil {
			return err
		}
		s, ok := parsed.(string)
		if !ok {
			s = fmt.Sprint(parsed)
		}
		items = append(items, s)
		return nil
	}
	for _, r := range inner {
		if escape {
			b.WriteRune(r)
			escape = false
			continue
		}
		if quote != 0 {
			if r == '\\' && quote == '"' {
				escape = true
				b.WriteRune(r)
				continue
			}
			if r == quote {
				quote = 0
			}
			b.WriteRune(r)
			continue
		}
		switch r {
		case '"', '\'':
			quote = r
			b.WriteRune(r)
		case ',':
			if err := flush(); err != nil {
				return nil, err
			}
		default:
			b.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("malformed frontmatter: unterminated quoted list item")
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return items, nil
}

func unquote(value string) (string, error) {
	if len(value) < 2 || value[0] != value[len(value)-1] {
		return "", fmt.Errorf("malformed frontmatter: unterminated quoted string")
	}
	quote := value[0]
	inner := value[1 : len(value)-1]
	if quote == '\'' {
		return strings.ReplaceAll(inner, "''", "'"), nil
	}
	var b strings.Builder
	escape := false
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if escape {
			switch c {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case '\\', '"':
				b.WriteByte(c)
			default:
				return "", fmt.Errorf("malformed frontmatter: unsupported escape")
			}
			escape = false
			continue
		}
		if c == '\\' {
			escape = true
			continue
		}
		b.WriteByte(c)
	}
	if escape {
		return "", fmt.Errorf("malformed frontmatter: unterminated escape")
	}
	return b.String(), nil
}

func validMetaKey(key string) error {
	if key == "" || len(key) > 64 {
		return fmt.Errorf("malformed frontmatter: invalid key")
	}
	for i, r := range key {
		if r > unicode.MaxASCII || !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-') {
			return fmt.Errorf("malformed frontmatter: invalid key")
		}
		if i == 0 && unicode.IsDigit(r) {
			return fmt.Errorf("malformed frontmatter: invalid key")
		}
	}
	return nil
}

func metaString(m map[string]any, keys ...string) (string, bool, error) {
	for _, key := range keys {
		v, ok := m[key]
		if !ok {
			continue
		}
		switch t := v.(type) {
		case string:
			return t, true, nil
		case bool:
			return "", true, fmt.Errorf("malformed frontmatter: %s must be a string", key)
		default:
			return "", true, fmt.Errorf("malformed frontmatter: %s must be a string", key)
		}
	}
	return "", false, nil
}

func metaBool(m map[string]any, keys ...string) (bool, bool, error) {
	for _, key := range keys {
		v, ok := m[key]
		if !ok {
			continue
		}
		switch t := v.(type) {
		case bool:
			return t, true, nil
		case string:
			switch strings.ToLower(strings.TrimSpace(t)) {
			case "true":
				return true, true, nil
			case "false":
				return false, true, nil
			}
		}
		return false, true, fmt.Errorf("malformed frontmatter: %s must be a boolean", key)
	}
	return false, false, nil
}

func metaStrings(m map[string]any, key string) ([]string, error) {
	v, ok := m[key]
	if !ok {
		return nil, nil
	}
	switch t := v.(type) {
	case []string:
		return append([]string(nil), t...), nil
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("malformed frontmatter: %s must be a string list", key)
			}
			out = append(out, s)
		}
		return out, nil
	case string:
		if strings.TrimSpace(t) == "" {
			return []string{}, nil
		}
		parts := strings.Split(t, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" {
				return nil, fmt.Errorf("malformed frontmatter: empty list item")
			}
			out = append(out, p)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("malformed frontmatter: %s must be a string list", key)
	}
}

func validateText(field, value string, max int, singleLine bool) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("malformed frontmatter: %s is not valid UTF-8", field)
	}
	if len(value) > max {
		return fmt.Errorf("malformed frontmatter: %s exceeds %d bytes", field, max)
	}
	if singleLine && strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("malformed frontmatter: %s must be a single line", field)
	}
	for _, r := range value {
		if r < 0x20 && r != '\t' {
			return fmt.Errorf("malformed frontmatter: %s contains control characters", field)
		}
	}
	return nil
}

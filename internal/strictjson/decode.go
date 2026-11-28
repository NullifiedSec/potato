// Package strictjson rejects ambiguous operator-authored JSON before decoding
// typed settings. Go's standard decoder otherwise accepts duplicate keys.
package strictjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Decode is for bounded configuration/metadata documents, not arbitrary
// content maps with case-sensitive keys. Reject folded duplicate names to
// match the standard decoder's case-insensitive struct-field matching.
func Decode(data []byte, dst any) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("invalid UTF-8 JSON")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := scan(d, 0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("expected exactly one JSON value")
	}
	d = json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	return nil
}
func scan(d *json.Decoder, depth int) error {
	if depth > 64 {
		return fmt.Errorf("JSON nesting exceeds limit")
	}
	tok, err := d.Token()
	if err != nil {
		return err
	}
	switch tok {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return err
			}
			key, ok := k.(string)
			if !ok {
				return fmt.Errorf("invalid JSON object key")
			}
			// Schema keys are ASCII; EqualFold also handles Unicode aliases of ASCII.
			folded := strings.Map(func(r rune) rune {
				min := r
				for n := unicode.SimpleFold(r); n != r; n = unicode.SimpleFold(n) {
					if n < min {
						min = n
					}
				}
				return min
			}, key)
			if seen[folded] {
				return fmt.Errorf("duplicate JSON object key")
			}
			seen[folded] = true
			if err := scan(d, depth+1); err != nil {
				return err
			}
		}
		end, err := d.Token()
		if err != nil || end != json.Delim('}') {
			return fmt.Errorf("invalid JSON object")
		}
	case json.Delim('['):
		for d.More() {
			if err := scan(d, depth+1); err != nil {
				return err
			}
		}
		end, err := d.Token()
		if err != nil || end != json.Delim(']') {
			return fmt.Errorf("invalid JSON array")
		}
	}
	return nil
}

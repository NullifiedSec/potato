// Package strictjson rejects ambiguous operator-authored JSON before decoding
// typed settings. Go's standard decoder otherwise accepts duplicate keys.
package strictjson

import internal "github.com/NullifiedSec/potato/internal/strictjson"

// Decode is for bounded configuration/metadata documents, not arbitrary
// content maps with case-sensitive keys. Reject folded duplicate names to
// match the standard decoder's case-insensitive struct-field matching.
func Decode(data []byte, dst any) error { return internal.Decode(data, dst) }

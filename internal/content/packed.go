package content

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
)

const PackMagic = "POTPACK1"
const MaxPackedBytes int64 = 1 << 30
const MaxDirectoryBytes = 8 << 20

type Span struct{ Offset, Size int64 }
type PackedEntry struct {
	Variants map[string][3]Span
	Media    map[string]Span
}
type packedDirectory struct {
	Package Package
	Entries []PackedEntry
}
type Packed struct {
	Bundle  *Bundle
	file    *os.File
	entries []PackedEntry
	base    int64
}

func (p *Packed) Close() error { return p.file.Close() }
func (p *Packed) Reader(s Span) *io.SectionReader {
	return io.NewSectionReader(p.file, p.base+s.Offset, s.Size)
}
func (p *Packed) Variant(e *Entry, key string) ([3]Span, bool) {
	i := p.Bundle.entryPosition(e)
	if i < 0 {
		return [3]Span{}, false
	}
	v, ok := p.entries[i].Variants[key]
	return v, ok
}
func (p *Packed) Media(e *Entry, key string) (Span, bool) {
	i := p.Bundle.entryPosition(e)
	if i < 0 {
		return Span{}, false
	}
	v, ok := p.entries[i].Media[key]
	return v, ok
}

// WritePacked writes deterministic metadata and a raw payload spool. The spool
// is owned by the caller; bytes are appended one entry at a time.
type PackWriter struct {
	dir    packedDirectory
	spool  io.Writer
	offset int64
}

func NewPackWriter(spool io.Writer) *PackWriter {
	return &PackWriter{dir: packedDirectory{Package: NewPackage(Bundle{Version: BundleVersion, Index: map[string]map[string][]int{}})}, spool: spool}
}
func (p *PackWriter) Append(b Bundle) error {
	if err := NewPackage(b).Validate(); err != nil {
		return err
	}
	base := len(p.dir.Package.Bundle.Entries)
	if base+len(b.Entries) > 10000 {
		return fmt.Errorf("too many entries")
	}
	put := func(data []byte) (Span, error) {
		if len(data) == 0 || p.offset+int64(len(data)) > MaxPackedBytes {
			return Span{}, fmt.Errorf("invalid packed payload size")
		}
		s := Span{p.offset, int64(len(data))}
		n, err := p.spool.Write(data)
		if err != nil {
			return Span{}, err
		}
		if n != len(data) {
			return Span{}, io.ErrShortWrite
		}
		p.offset += int64(n)
		return s, nil
	}
	for _, e := range b.Entries {
		r := PackedEntry{Variants: map[string][3]Span{}, Media: map[string]Span{}}
		// Metadata retains map keys but never retains the payload byte slices.
		variants := map[string]Variant{}
		media := map[string]Media{}
		for _, mode := range privacy.Modes() {
			for _, profile := range delivery.Profiles() {
				key := privacy.VariantKey(mode, string(profile))
				v := e.Variants[key]
				var spans [3]Span
				for i, data := range [][]byte{v.HTML, v.Gzip, v.Brotli} {
					s, err := put(data)
					if err != nil {
						return err
					}
					spans[i] = s
				}
				r.Variants[key] = spans
				variants[key] = Variant{}
			}
		}
		keys := make([]string, 0, len(e.Media))
		for k := range e.Media {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			m := e.Media[k]
			s, err := put(m.Data)
			if err != nil {
				return err
			}
			r.Media[k] = s
			m.Data = nil
			media[k] = m
		}
		e.Variants = variants
		e.Media = media
		p.dir.Package.Bundle.Entries = append(p.dir.Package.Bundle.Entries, e)
		p.dir.Entries = append(p.dir.Entries, r)
	}
	for locale, terms := range b.Index {
		if p.dir.Package.Bundle.Index[locale] == nil {
			p.dir.Package.Bundle.Index[locale] = map[string][]int{}
		}
		for term, ids := range terms {
			for _, i := range ids {
				p.dir.Package.Bundle.Index[locale][term] = append(p.dir.Package.Bundle.Index[locale][term], base+i)
			}
		}
	}
	return nil
}
func (p *PackWriter) Finish(w io.Writer, spool io.Reader) error {
	meta, err := json.Marshal(p.dir)
	if err != nil {
		return err
	}
	if len(meta) > MaxDirectoryBytes || int64(len(meta))+16+p.offset > MaxPackedBytes {
		return fmt.Errorf("packed directory or file exceeds cap")
	}
	var header [16]byte
	copy(header[:8], PackMagic)
	binary.LittleEndian.PutUint64(header[8:], uint64(len(meta)))
	if _, err = w.Write(header[:]); err != nil {
		return err
	}
	if _, err = w.Write(meta); err != nil {
		return err
	}
	n, err := io.CopyBuffer(w, spool, make([]byte, 8192))
	if err != nil {
		return err
	}
	if n != p.offset {
		return fmt.Errorf("spool length changed")
	}
	return nil
}

func LoadPacked(path, digest string) (out *Packed, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 16 || info.Size() > MaxPackedBytes {
		return nil, fmt.Errorf("invalid packed file size")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if out == nil {
			f.Close()
		}
	}()
	fi, err := f.Stat()
	if err != nil || !os.SameFile(info, fi) {
		return nil, fmt.Errorf("packed file changed")
	}
	h := sha256.New()
	if _, err = io.CopyBuffer(h, io.NewSectionReader(f, 0, fi.Size()), make([]byte, 8192)); err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != digest {
		return nil, fmt.Errorf("package digest mismatch")
	}
	var header [16]byte
	if _, err = f.ReadAt(header[:], 0); err != nil {
		return nil, err
	}
	if string(header[:8]) != PackMagic {
		return nil, fmt.Errorf("unknown packed format")
	}
	n := binary.LittleEndian.Uint64(header[8:])
	if n == 0 || n > MaxDirectoryBytes || n > uint64(fi.Size()-16) {
		return nil, fmt.Errorf("invalid packed directory size")
	}
	meta := make([]byte, int(n))
	if _, err = f.ReadAt(meta, 16); err != nil {
		return nil, err
	}
	var d packedDirectory
	dec := json.NewDecoder(bytes.NewReader(meta))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&d); err != nil {
		return nil, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("trailing directory data")
	}
	p := &Packed{Bundle: &d.Package.Bundle, file: f, entries: d.Entries, base: 16 + int64(n)}
	if len(p.entries) != len(p.Bundle.Entries) {
		return nil, fmt.Errorf("entry directory mismatch")
	}
	offset := int64(0)
	total := fi.Size() - p.base
	check := func(s Span) bool {
		if s.Offset != offset || s.Size <= 0 || s.Size > total-offset {
			return false
		}
		offset += s.Size
		return true
	}
	err = d.Package.validate(func(i int, e Entry) error {
		r := p.entries[i]
		if len(r.Variants) != 9 || len(r.Media) != len(e.Media) {
			return fmt.Errorf("invalid packed entries")
		}
		for _, mode := range privacy.Modes() {
			for _, profile := range delivery.Profiles() {
				k := privacy.VariantKey(mode, string(profile))
				v, ok := e.Variants[k]
				sp, exists := r.Variants[k]
				if !ok || !exists || len(v.HTML)+len(v.Gzip)+len(v.Brotli) != 0 {
					return fmt.Errorf("invalid packed representation")
				}
				for _, s := range sp {
					if !check(s) {
						return fmt.Errorf("invalid packed range")
					}
				}
			}
		}
		keys := make([]string, 0, len(e.Media))
		for k := range e.Media {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			m := e.Media[k]
			s, ok := r.Media[k]
			if !ok || len(m.Data) != 0 || !check(s) || s.Size > 8<<20 || !validMedia(k, m) {
				return fmt.Errorf("invalid packed media")
			}
			h := sha256.New()
			if _, err := io.CopyBuffer(h, p.Reader(s), make([]byte, 8192)); err != nil {
				return err
			}
			if !strings.HasPrefix(k, fmt.Sprintf("%x/", h.Sum(nil))) {
				return fmt.Errorf("packed media hash mismatch")
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if offset != total {
		return nil, fmt.Errorf("unused packed bytes")
	}
	p.Bundle.prepare()
	p.Bundle.PrepareSearch()
	return p, nil
}

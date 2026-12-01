package site

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/NullifiedSec/potato/internal/content"
	"testing"
	"time"
)

func TestSitemapCacheTransitions(t *testing.T) {
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	b := &content.Bundle{Entries: []content.Entry{{ID: "future", Locale: "en", Status: content.Scheduled, Indexable: true, Window: content.Window{PublishAt: &start, ExpireAt: &end}}, {ID: "hidden", Locale: "bn", Status: content.Unlisted, Indexable: true, Window: content.Window{PublishAt: &start}}}}
	c := newSitemapCache(b)
	calls := 0
	for i, tc := range []struct {
		now     time.Time
		visible bool
		count   int
	}{
		{start.Add(-time.Nanosecond), false, 1}, {start.Add(-time.Second), false, 1},
		{start, true, 2}, {start.Add(time.Minute), true, 2}, {end, false, 3},
		{start, true, 4}, {start.Add(-time.Second), false, 5},
	} {
		body, err := c.get(tc.now, func() ([]byte, error) { calls++; return sitemapBytes("https://example.test", b, tc.now) })
		if err != nil || bytes.Contains(body, []byte("/en/blog/future")) != tc.visible || bytes.Contains(body, []byte("/bn/blog/hidden")) || calls != tc.count {
			t.Fatal(i, calls, err, string(body))
		}
	}
}
func TestSitemapCacheBoundsAndErrors(t *testing.T) {
	c := newSitemapCache(&content.Bundle{})
	now := time.Now()
	calls := 0
	for range 2 {
		body, err := c.get(now, func() ([]byte, error) { calls++; return make([]byte, maxSitemapCacheBytes+1), nil })
		if err != nil || len(body) != maxSitemapCacheBytes+1 || c.body != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	if _, err := c.get(now, func() ([]byte, error) { return nil, errors.New("failure") }); err == nil {
		t.Fatal("error lost")
	}
	if _, err := c.get(now, func() ([]byte, error) { return []byte("ok"), nil }); err != nil || string(c.body) != "ok" {
		t.Fatal(err)
	}
}

func BenchmarkSitemapSnapshot(b *testing.B) {
	bundle := &content.Bundle{}
	for i := 0; i < 1002; i++ {
		bundle.Entries = append(bundle.Entries, content.Entry{ID: fmt.Sprintf("article-%04d", i), Locale: "en", Status: content.Published, Indexable: true})
	}
	now := time.Now()
	build := func() ([]byte, error) { return sitemapBytes("https://example.test", bundle, now) }
	b.Run("uncached", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := build(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("warm", func(b *testing.B) {
		c := newSitemapCache(bundle)
		if _, err := c.get(now, build); err != nil {
			b.Fatal(err)
		}
		b.ResetTimer()
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := c.get(now, build); err != nil {
				b.Fatal(err)
			}
		}
	})
}

package site

import (
	"encoding/xml"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/NullifiedSec/potato/internal/content"
)

const maxSitemapCacheBytes = 256 << 10

// One bounded, generation-local snapshot. The transition interval is derived
// from the request clock rather than a timer, including on clock rollback.
// HTTP responses remain no-store; private and strict never reach this cache.
type sitemapCache struct {
	mu       sync.Mutex
	events   []time.Time
	interval int
	body     []byte
}

func newSitemapCache(b *content.Bundle) *sitemapCache {
	c := &sitemapCache{interval: -1}
	for _, e := range b.Entries {
		if !e.Indexable || (e.Status != content.Published && e.Status != content.Scheduled) {
			continue
		}
		for _, p := range []*time.Time{e.Window.PublishAt, e.Window.ExpireAt} {
			if p != nil {
				c.events = append(c.events, *p)
			}
		}
	}
	sort.Slice(c.events, func(i, j int) bool { return c.events[i].Before(c.events[j]) })
	return c
}
func (c *sitemapCache) get(now time.Time, build func() ([]byte, error)) ([]byte, error) {
	interval := sort.Search(len(c.events), func(i int) bool { return c.events[i].After(now) })
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.body != nil && c.interval == interval {
		return c.body, nil
	}
	c.body = nil
	body, err := build()
	if err != nil {
		return nil, err
	}
	if len(body) <= maxSitemapCacheBytes {
		c.body = body
		c.interval = interval
	}
	return body, nil
}

var errSitemapCapacity = fmt.Errorf("sitemap capacity exceeded")

func sitemapBytes(origin string, b *content.Bundle, now time.Time) ([]byte, error) {
	doc := sitemap{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, code := range content.Locales() {
		for _, suffix := range []string{"/", "/blog"} {
			doc.URLs = append(doc.URLs, sitemapURL{origin + "/" + code + suffix})
		}
	}
	for _, e := range b.Entries {
		if e.Searchable(now) {
			if len(doc.URLs) >= 10000 {
				return nil, errSitemapCapacity
			}
			doc.URLs = append(doc.URLs, sitemapURL{origin + e.URL()})
		}
	}
	body, err := xml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), body...), nil
}

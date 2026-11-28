package content

import (
	"reflect"
	"testing"
	"time"
)

func TestPublicationBoundaries(t *testing.T) {
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	for _, status := range []Status{Draft, Preview, Scheduled, Published, Unlisted, Archived, Expired} {
		e := Entry{Status: status, Window: Window{PublishAt: &start, ExpireAt: &end}, Indexable: true}
		if e.Visible(start.Add(-time.Nanosecond)) || e.Visible(end) {
			t.Fatalf("%s leaked outside its window", status)
		}
		visible := status == Scheduled || status == Published || status == Unlisted
		if e.Visible(start) != visible || e.Listed(start) != (visible && status != Unlisted) || e.Searchable(start) != (visible && status != Unlisted) {
			t.Fatalf("wrong policy for %s", status)
		}
	}
	e := Entry{Status: Published, Indexable: false}
	if !e.Visible(start) || !e.Listed(start) || e.Searchable(start) {
		t.Fatal("indexable false should affect search, not access")
	}
}

func TestUnicodeTokens(t *testing.T) {
	got := Tokens("ENGINE, বাংলা! 123")
	if !reflect.DeepEqual(got, []string{"engine", "বাংলা", "123"}) {
		t.Fatalf("%q", got)
	}
}

func TestSearchVisibility(t *testing.T) {
	now := time.Now()
	future := now.Add(time.Hour)
	b := Bundle{Entries: []Entry{
		{ID: "public", Locale: "en", Title: "Public", Status: Published, Indexable: true},
		{ID: "future", Locale: "en", Status: Scheduled, Window: Window{PublishAt: &future}, Indexable: true},
		{ID: "hidden", Locale: "en", Status: Unlisted, Indexable: true},
		{ID: "noindex", Locale: "en", Status: Published},
		{ID: "other", Locale: "bn", Status: Published, Indexable: true},
	}, Index: map[string]map[string][]int{"en": {"test": {0, 1, 2, 3, 4}, "word": {0}}}}
	for _, query := range []string{"test", "test test", "test word"} {
		got := b.Search("en", query, now)
		if len(got) != 1 || got[0].URL != "/en/blog/public" {
			t.Fatalf("%q: %+v", query, got)
		}
	}
	if len(b.Search("en", "test missing", now)) != 0 {
		t.Fatal("expected AND matching")
	}
	if len(b.Search("en", "test", future)) != 2 {
		t.Fatal("scheduled post not activated")
	}
}

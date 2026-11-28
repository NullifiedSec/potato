package content

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestTitleRanking(t *testing.T) {
	now := time.Now()
	b := Bundle{Index: map[string]map[string][]int{"en": {"potato": {}, "engine": {}}}}
	for i := 0; i < 70; i++ {
		e := Entry{ID: fmt.Sprintf("entry-%d", i), Title: "Other article", Locale: "en", Status: Published, Indexable: true}
		if i == 64 {
			e.Title = "Potato"
		}
		if i == 65 || i == 66 {
			e.Title = "POTATO Engine"
		}
		if i == 67 {
			e.Title = "Potato Engine"
			e.Status = Unlisted
		}
		if i == 68 {
			e.Title = "Potato Engine"
			e.Indexable = false
		}
		if i == 69 {
			e.Title = "Potato Engine"
			e.Status = Scheduled
			future := now.Add(time.Hour)
			e.Window.PublishAt = &future
		}
		b.Entries = append(b.Entries, e)
		for _, term := range []string{"potato", "engine"} {
			b.Index["en"][term] = append(b.Index["en"][term], i)
		}
	}
	a := b.Search("en", "potato engine", now)
	b.PrepareSearch()
	got := b.Search("en", "potato potato engine", now)
	if !reflect.DeepEqual(a, got) || len(got) != 50 {
		t.Fatal("prepared ranking mismatch", got)
	}
	for i, id := range []string{"entry-65", "entry-66", "entry-64", "entry-0"} {
		if got[i].URL != "/en/blog/"+id {
			t.Fatal(got[i])
		}
	}
	if len(b.Search("en", "potato missing", now)) != 0 {
		t.Fatal("AND matching changed")
	}
}
func TestNormalizedTitleRanking(t *testing.T) {
	for _, tc := range []struct{ locale, query, title string }{{"ar", "البحث 123", "الـبَحث ١٢٣"}, {"bn", "বাংলা 123", "বাংলা ১২৩"}, {"en", "cafe\u0301", "CAFÉ"}} {
		b := Bundle{Entries: []Entry{{ID: "body", Locale: tc.locale, Title: "Other", Status: Published, Indexable: true}, {ID: "title", Locale: tc.locale, Title: tc.title, Status: Published, Indexable: true}}, Index: map[string]map[string][]int{tc.locale: {}}}
		for _, term := range TokensFor(tc.locale, tc.query) {
			b.Index[tc.locale][term] = []int{0, 1}
		}
		b.PrepareSearch()
		if got := b.Search(tc.locale, tc.query, time.Now()); len(got) != 2 || got[0].URL != "/"+tc.locale+"/blog/title" {
			t.Fatal(tc, got)
		}
	}
}

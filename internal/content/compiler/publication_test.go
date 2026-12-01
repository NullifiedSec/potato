package compiler

import (
	"github.com/NullifiedSec/potato/internal/content"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestPublicationPlanAndHistory(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "source")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, "article", `{"id":"article","status":"scheduled","publication":{"publishAt":"2099-01-01T00:00:00Z","expireAt":"2099-01-03T00:00:00Z"},"locales":{"en":{"source":"en.md","title":"English"},"bn":{"source":"bn.md","title":"Bengali","publishAt":"2099-01-02T00:00:00Z"},"ar":{"source":"ar.md","title":"Held","status":"draft"}}}`, "Public")
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		at     time.Time
		states []string
		next   time.Time
	}{
		{start.Add(-time.Nanosecond), []string{"held", "pending", "pending"}, start},
		{start, []string{"held", "pending", "visible"}, start.Add(24 * time.Hour)},
		{start.Add(24 * time.Hour), []string{"held", "visible", "visible"}, start.Add(48 * time.Hour)},
		{start.Add(48 * time.Hour), []string{"held", "expired", "expired"}, time.Time{}},
	} {
		p, err := PlanPublication(root, c.at)
		if err != nil {
			t.Fatal(err)
		}
		var states []string
		for _, v := range p.Translations {
			states = append(states, v.State)
		}
		if !reflect.DeepEqual(states, c.states) {
			t.Fatal(states, c.states)
		}
		if c.next.IsZero() {
			if p.Next != nil {
				t.Fatal(p.Next)
			}
		} else if p.Next == nil || !p.Next.Equal(c.next) {
			t.Fatal(p.Next, c.next)
		}
	}
	dir := filepath.Join(base, "history")
	a, err := SaveRevision(root, "article", dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := SaveRevision(root, "article", dir)
	if err != nil || again.SHA256 != a.SHA256 {
		t.Fatal(err)
	}
	if err = SetPublication(root, "article", content.Archived, nil, nil); err != nil {
		t.Fatal(err)
	}
	b, err := SaveRevision(root, "article", dir)
	if err != nil || a.SHA256 == b.SHA256 {
		t.Fatal(err)
	}
	rows, err := ListRevisions(root, "article", dir)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	if _, err = SaveRevision(root, "article", filepath.Join(root, "inside")); err == nil {
		t.Fatal("revision inside source")
	}
	f := filepath.Join(dir, "article-"+a.SHA256+".json")
	if err = os.WriteFile(f, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ListRevisions(root, "article", dir); err == nil {
		t.Fatal("corruption accepted")
	}
	if _, err = SaveRevision(root, "article", root); err == nil {
		t.Fatal("source destination")
	}
}

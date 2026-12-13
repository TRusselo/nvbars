package events

import (
	"path/filepath"
	"testing"
	"time"
)

func TestLogPersistsAndPrunes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	l.Add(Event{Time: now.Add(-48 * time.Hour), Kind: Loaded, Model: "old"})
	l.Add(Event{Time: now.Add(-time.Hour), Kind: Unloaded, Model: "new", Reason: "keep-alive expired"})
	again, _ := Open(path)
	if got := again.List(10); len(got) != 2 || got[0].Model != "new" {
		t.Fatalf("reloaded = %+v", got)
	}
	again.Prune(24 * time.Hour)
	third, _ := Open(path)
	if got := third.List(10); len(got) != 1 || got[0].Model != "new" {
		t.Fatalf("after prune = %+v", got)
	}
	if got := third.List(0); len(got) != 1 {
		t.Fatalf("limit 0 = %+v", got)
	}
}

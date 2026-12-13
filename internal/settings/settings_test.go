package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpdatePersistsAndValidates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Get(); got.HistoryMinutes != 60 || got.Sort != "usage" {
		t.Fatalf("defaults: %+v", got)
	}
	_, err = st.Update(func(s *Settings) {
		s.HistoryMinutes = 180
		s.Ollama = append(s.Ollama, Endpoint{Name: "ollama-2", URL: "http://192.168.1.12:11435", Container: "ollama-2"})
		s.Colors["emby"] = "#4cc38a"
	})
	if err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if g := again.Get(); g.HistoryMinutes != 180 || len(g.Ollama) != 1 || g.Colors["emby"] != "#4cc38a" {
		t.Fatalf("reloaded: %+v", g)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
	// Removing a colour with "".
	st.Update(func(s *Settings) { s.Colors["emby"] = "" })
	if _, ok := st.Get().Colors["emby"]; ok {
		t.Error("colour not removed")
	}
}

func TestInvalidChangesAreRejected(t *testing.T) {
	st, _ := Open("")
	bad := []func(*Settings){
		func(s *Settings) { s.HistoryMinutes = 1 },
		func(s *Settings) { s.EventDays = 0 },
		func(s *Settings) { s.Sort = "random" },
		func(s *Settings) { s.Ollama = []Endpoint{{Name: "a b", URL: "http://x:1"}} },
		func(s *Settings) { s.Ollama = []Endpoint{{Name: "a", URL: "ftp://x"}} },
		func(s *Settings) { s.Ollama = []Endpoint{{Name: "a", URL: "http://u:p@x:1"}} },
		func(s *Settings) { s.Ollama = []Endpoint{{Name: "a", URL: "http://x"}, {Name: "a", URL: "http://y"}} },
		func(s *Settings) { s.Colors["x"] = "red" },
	}
	for i, f := range bad {
		if _, err := st.Update(f); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	if st.Get().HistoryMinutes != 60 {
		t.Error("a rejected change leaked through")
	}
}

func TestOldFilesLoseAutomaticColours(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte(`{"historyMinutes":60,"eventDays":30,"sort":"usage","showStopped":true,"ollama":[],"colors":{"sonarr":"#f5b841"}}`), 0o600)
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Get().Colors) != 0 {
		t.Fatalf("colours = %v", st.Get().Colors)
	}
}

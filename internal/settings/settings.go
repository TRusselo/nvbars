// Package settings holds the options that can be changed from the UI, kept in
// a small JSON file so they survive a restart without touching the container's
// own configuration.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// Endpoint is an Ollama server added from the UI.
type Endpoint struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	Container string `json:"container,omitempty"`
	Host      string `json:"host,omitempty"`
}

// Settings is everything the UI may change.
type Settings struct {
	HistoryMinutes int               `json:"historyMinutes"` // how far back the graphs go
	EventDays      int               `json:"eventDays"`      // how long load/unload events are kept
	Sort           string            `json:"sort"`           // "usage" or "name"
	ShowStopped    bool              `json:"showStopped"`    // list stopped containers that can use a card
	AutoReload     bool              `json:"autoReload"`     // reload a model that spilled into RAM once the card has room (needs actions on)
	Ollama         []Endpoint        `json:"ollama"`         // added here, merged with the ones from the environment
	Colors         map[string]string `json:"colors"`         // colours chosen on the settings page: container name -> #rrggbb
	ColorsVersion  int               `json:"colorsVersion"`  // 2: Colors holds only chosen colours (version 1 also saved automatic ones)
	UnraidURL      string            `json:"unraidUrl"`      // Unraid's web UI, for "Edit in Unraid" links; empty: this page's host on the same scheme
	RequireKey     bool              `json:"requireKey"`     // viewing needs a login or an API key (only enforced when a password is set)
}

// Default returns the settings used before anything is changed.
func Default() Settings {
	return Settings{HistoryMinutes: 60, EventDays: 30, Sort: "usage", ShowStopped: true, Ollama: []Endpoint{}, Colors: map[string]string{}, ColorsVersion: 2}
}

var (
	nameRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// Validate checks s and fixes nothing: callers get a reason to show.
func (s Settings) Validate() error {
	if s.HistoryMinutes < 5 || s.HistoryMinutes > 1440 {
		return errors.New("history must be between 5 minutes and 24 hours")
	}
	if s.EventDays < 1 || s.EventDays > 365 {
		return errors.New("event history must be between 1 and 365 days")
	}
	if s.Sort != "usage" && s.Sort != "name" {
		return errors.New(`sort must be "usage" or "name"`)
	}
	if len(s.Ollama) > 20 {
		return errors.New("at most 20 Ollama servers")
	}
	seen := map[string]bool{}
	for _, e := range s.Ollama {
		if !nameRe.MatchString(e.Name) {
			return fmt.Errorf("Ollama name %q: use letters, digits, . _ - (max 40)", e.Name)
		}
		if seen[e.Name] {
			return fmt.Errorf("two Ollama servers are called %q", e.Name)
		}
		seen[e.Name] = true
		u, err := url.Parse(e.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return fmt.Errorf("%s: the URL must look like http://host:11434", e.Name)
		}
		if len(e.Container) > 100 || len(e.Host) > 100 {
			return fmt.Errorf("%s: container or host name too long", e.Name)
		}
	}
	if s.UnraidURL != "" {
		u, err := url.Parse(s.UnraidURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || len(s.UnraidURL) > 200 {
			return errors.New("the Unraid address must look like http://192.168.1.12")
		}
	}
	if len(s.Colors) > 500 {
		return errors.New("too many colours")
	}
	for n, c := range s.Colors {
		if n == "" || len(n) > 200 || !colorRe.MatchString(c) {
			return fmt.Errorf("colour for %q must be #rrggbb", n)
		}
	}
	return nil
}

// Store keeps Settings in memory and, if it has a path, on disk.
type Store struct {
	path string
	mu   sync.RWMutex
	cur  Settings
}

// Open loads path, or starts from the defaults if it does not exist. An empty
// path keeps the settings in memory only.
func Open(path string) (*Store, error) {
	st := &Store{path: path, cur: Default()}
	if path == "" {
		return st, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	st.cur.ColorsVersion = 0 // a file without the field is an old one
	if err := json.Unmarshal(b, &st.cur); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if st.cur.ColorsVersion < 2 {
		st.cur.Colors, st.cur.ColorsVersion = map[string]string{}, 2 // old files saved automatic colours as if chosen
	}
	if st.cur.Colors == nil {
		st.cur.Colors = map[string]string{}
	}
	if st.cur.Ollama == nil {
		st.cur.Ollama = []Endpoint{}
	}
	if err := st.cur.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return st, nil
}

// Persistent reports whether changes survive a restart.
func (st *Store) Persistent() bool { return st.path != "" }

// Get returns a copy of the current settings.
func (st *Store) Get() Settings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return clone(st.cur)
}

func clone(s Settings) Settings {
	s.Ollama = append([]Endpoint{}, s.Ollama...)
	c := make(map[string]string, len(s.Colors))
	for k, v := range s.Colors {
		c[k] = v
	}
	s.Colors = c
	return s
}

// Update applies change to a copy, validates it and saves it. If anything
// fails the settings stay as they were.
func (st *Store) Update(change func(*Settings)) (Settings, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	next := clone(st.cur)
	change(&next)
	for k, v := range next.Colors { // an empty colour means "forget it"
		if v == "" {
			delete(next.Colors, k)
		}
	}
	if err := next.Validate(); err != nil {
		return clone(st.cur), err
	}
	if err := st.save(next); err != nil {
		return clone(st.cur), err
	}
	st.cur = next
	return clone(next), nil
}

func (st *Store) save(s Settings) error {
	if st.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(st.path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), st.path)
}

// Redacted returns s without the Ollama URLs, for viewers who are not logged in.
func (s Settings) Redacted() Settings {
	s = clone(s)
	for i := range s.Ollama {
		s.Ollama[i].URL = ""
	}
	return s
}

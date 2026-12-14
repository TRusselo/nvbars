// Package apikeys keeps the API keys that let other programs (the Unraid
// plugin, Home Assistant, scripts) use the hub without the login password.
//
// A key is shown once when it is made. Only its SHA-256 hash is stored, so a
// copy of the file does not reveal usable keys.
package apikeys

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Scopes. An actions key can also read.
const (
	Read    = "read"
	Actions = "actions"
)

// Prefix starts every key so it is easy to recognise in a config file.
const Prefix = "nvb_"

// Key is one stored key. Hash is never sent to the browser.
type Key struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Scope    string    `json:"scope"`
	Hint     string    `json:"hint"` // the first characters, to tell keys apart
	Hash     string    `json:"hash,omitempty"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"lastUsed,omitzero"`
}

// Allows reports whether the key's scope covers need.
func (k Key) Allows(need string) bool {
	return k.Scope == need || (k.Scope == Actions && need == Read)
}

// Store keeps keys in memory and, if it has a path, on disk.
type Store struct {
	path string
	mu   sync.Mutex
	keys []Key
	// last time LastUsed was written to disk; it is saved at most once a minute
	saved time.Time
}

const maxKeys = 50

// Open loads path, or starts empty if it does not exist. An empty path keeps
// keys in memory only.
func Open(path string) (*Store, error) {
	st := &Store{path: path}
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
	if err := json.Unmarshal(b, &st.keys); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return st, nil
}

// Persistent reports whether keys survive a restart.
func (s *Store) Persistent() bool { return s.path != "" }

// List returns the keys without their hashes, newest first.
func (s *Store) List() []Key {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Key, len(s.keys))
	for i, k := range s.keys {
		k.Hash = ""
		out[len(s.keys)-1-i] = k
	}
	return out
}

// Create makes a key and returns it with its secret, which is not kept.
func (s *Store) Create(name, scope string) (Key, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 60 {
		return Key{}, "", errors.New("give the key a name of up to 60 characters")
	}
	if scope != Read && scope != Actions {
		return Key{}, "", errors.New("scope must be read or actions")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.keys) >= maxKeys {
		return Key{}, "", fmt.Errorf("at most %d keys; revoke one first", maxKeys)
	}
	secret := Prefix + rand.Text() + rand.Text() // 52 base32 characters, 260 bits
	k := Key{
		ID: rand.Text()[:10], Name: name, Scope: scope, Hint: secret[:len(Prefix)+4],
		Hash: hash(secret), Created: time.Now().UTC().Truncate(time.Second),
	}
	next := append(slices.Clone(s.keys), k)
	if err := s.write(next); err != nil {
		return Key{}, "", err
	}
	s.keys = next
	k.Hash = ""
	return k, secret, nil
}

// Delete revokes the key with id.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.keys, func(k Key) bool { return k.ID == id })
	if i < 0 {
		return os.ErrNotExist
	}
	next := slices.Delete(slices.Clone(s.keys), i, i+1)
	if err := s.write(next); err != nil {
		return err
	}
	s.keys = next
	return nil
}

// Check returns the key that secret belongs to, and notes that it was used.
func (s *Store) Check(secret string) (Key, bool) {
	if !strings.HasPrefix(secret, Prefix) {
		return Key{}, false
	}
	h := hash(secret)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, k := range s.keys {
		if subtle.ConstantTimeCompare([]byte(k.Hash), []byte(h)) == 1 {
			now := time.Now().UTC().Truncate(time.Second)
			s.keys[i].LastUsed = now
			if now.Sub(s.saved) > time.Minute {
				s.saved = now
				s.write(s.keys) // best effort; only the last-used time is at stake
			}
			k = s.keys[i]
			k.Hash = ""
			return k, true
		}
	}
	return Key{}, false
}

func hash(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

// write saves keys atomically, readable by the owner only.
func (s *Store) write(keys []Key) error {
	if s.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(keys, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".apikeys-*")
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
	return os.Rename(tmp.Name(), s.path)
}

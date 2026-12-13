// Package events keeps a history of what happened to models and Ollama
// servers: loaded, unloaded (and why), unreachable, downloaded.
package events

import (
	"bufio"
	"encoding/json"
	"os"
	"sync"
	"time"
)

// Event kinds.
const (
	Loaded     = "loaded"
	Unloaded   = "unloaded"
	Down       = "instance_down"
	Up         = "instance_up"
	Pulled     = "pulled"
	PullFail   = "pull_failed"
	ReloadFail = "reload_failed"
)

// Other is something else that held video memory on the card at the time.
type Other struct {
	Name string `json:"name"`
	Mem  uint64 `json:"mem"`
}

// Event is one thing that happened.
type Event struct {
	Time     time.Time `json:"time"`
	Kind     string    `json:"kind"`
	Instance string    `json:"instance"`
	Model    string    `json:"model,omitempty"`
	GPU      string    `json:"gpu,omitempty"`  // UUID of the card, if known
	Card     string    `json:"card,omitempty"` // its name, for reading
	Host     string    `json:"host,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Certain  bool      `json:"certain"` // false when nvbars is inferring the reason
	Detail   string    `json:"detail,omitempty"`
	VRAM     uint64    `json:"vram,omitempty"`   // bytes of the model on the card
	Size     uint64    `json:"size,omitempty"`   // bytes of the whole model
	Others   []Other   `json:"others,omitempty"` // what else held video memory on the card when a model loaded
}

const maxKept = 5000

// Log is an append-only file with an in-memory copy. With no path it is
// memory only.
type Log struct {
	path string
	mu   sync.Mutex
	list []Event
}

// Open loads the events in path, if any.
func Open(path string) (*Log, error) {
	l := &Log{path: path}
	if path == "" {
		return l, nil
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil && !e.Time.IsZero() {
			l.list = append(l.list, e)
		}
	}
	return l, sc.Err()
}

// Add records an event. A file that cannot be written is not worth failing
// the poll for; the event is still kept in memory.
func (l *Log) Add(e Event) {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = append(l.list, e)
	if len(l.list) > maxKept {
		l.list = l.list[len(l.list)-maxKept:]
	}
	if l.path == "" {
		return
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	f.Write(append(b, '\n'))
	f.Close()
}

// List returns events newest first, at most limit of them.
func (l *Log) List(limit int) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	if limit <= 0 || limit > len(l.list) {
		limit = len(l.list)
	}
	out := make([]Event, 0, limit)
	for i := len(l.list) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, l.list[i])
	}
	return out
}

// Prune drops events older than keep and rewrites the file. It does nothing
// when nothing is old enough, so it is cheap to call often.
func (l *Log) Prune(keep time.Duration) {
	cutoff := time.Now().Add(-keep)
	l.mu.Lock()
	defer l.mu.Unlock()
	i := 0
	for i < len(l.list) && l.list[i].Time.Before(cutoff) {
		i++
	}
	if i == 0 {
		return
	}
	l.list = append([]Event{}, l.list[i:]...)
	if l.path == "" {
		return
	}
	tmp := l.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	w := bufio.NewWriter(f)
	for _, e := range l.list {
		b, _ := json.Marshal(e)
		w.Write(append(b, '\n'))
	}
	if w.Flush() != nil || f.Close() != nil {
		os.Remove(tmp)
		return
	}
	os.Rename(tmp, l.path)
}

package hub

import (
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/TRusselo/nvbars/internal/auth"
	"github.com/TRusselo/nvbars/internal/ollama"
)

// Options configure the HTTP server.
type Options struct {
	WorkloadActions bool   // tier 1: unload, load, pull. Off unless set.
	AuditPath       string // JSON lines; every action is appended
	UI              fs.FS  // static web UI, may be nil
}

type server struct {
	hub  *Hub
	auth *auth.Auth
	opts Options
	mu   sync.Mutex // guards the audit file
}

// NewServer returns the hub's HTTP API and UI.
func NewServer(h *Hub, a *auth.Auth, o Options) http.Handler {
	s := &server{hub: h, auth: a, opts: o}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/snapshot", s.snapshot)
	mux.HandleFunc("GET /api/v1/history", s.history)
	mux.HandleFunc("GET /api/v1/lint", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, h.State().Lint)
	})
	mux.HandleFunc("GET /api/v1/audit", s.audit)
	mux.HandleFunc("POST /api/v1/login", s.login)
	mux.HandleFunc("POST /api/v1/logout", func(w http.ResponseWriter, r *http.Request) {
		a.Logout(w, r)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/v1/actions/{action}", s.action)
	if o.UI != nil {
		mux.Handle("GET /", http.FileServerFS(o.UI))
	}
	// Rejects state-changing requests sent by other websites.
	return http.NewCrossOriginProtection().Handler(mux)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *server) snapshot(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		State
		Authed       bool `json:"authed"`
		LoginEnabled bool `json:"loginEnabled"`
		Actions      bool `json:"actions"`
	}{s.hub.State(), s.auth.Valid(r), s.auth.Enabled(), s.opts.WorkloadActions})
}

func (s *server) history(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.hub.History(r.URL.Query().Get("gpu"), 120))
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var body struct{ Password string }
	if !readJSON(w, r, &body) {
		return
	}
	if !s.auth.Login(w, body.Password) {
		fail(w, http.StatusUnauthorized, "wrong password")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		fail(w, http.StatusUnsupportedMediaType, "send application/json")
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return false
	}
	return true
}

var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,199}$`)

type auditEntry struct {
	Time     time.Time `json:"time"`
	From     string    `json:"from"`
	Action   string    `json:"action"`
	Instance string    `json:"instance"`
	Model    string    `json:"model"`
	Result   string    `json:"result"`
}

func (s *server) action(w http.ResponseWriter, r *http.Request) {
	if !s.auth.Valid(r) {
		fail(w, http.StatusUnauthorized, "log in first")
		return
	}
	if !s.opts.WorkloadActions {
		fail(w, http.StatusForbidden, "actions are turned off in the hub's settings")
		return
	}
	var body struct{ Instance, Model string }
	if !readJSON(w, r, &body) {
		return
	}
	action := r.PathValue("action")
	if action != "unload" && action != "load" && action != "pull" {
		fail(w, http.StatusNotFound, "unknown action")
		return
	}
	cfg, ok := s.hub.instance(body.Instance)
	if !ok {
		fail(w, http.StatusNotFound, "unknown instance")
		return
	}
	if !modelName.MatchString(body.Model) {
		fail(w, http.StatusBadRequest, "bad model name")
		return
	}
	from, _, _ := net.SplitHostPort(r.RemoteAddr)
	entry := auditEntry{From: from, Action: action, Instance: cfg.Name, Model: body.Model}
	// Refuse to act if the action cannot be recorded.
	entry.Result = "started"
	if err := s.record(entry); err != nil {
		fail(w, http.StatusInternalServerError, "cannot write audit log: "+err.Error())
		return
	}
	finish := func(err error) {
		entry.Result = "ok"
		if err != nil {
			entry.Result = "error: " + err.Error()
		}
		s.record(entry)
	}
	if action == "pull" {
		if !s.hub.startPull(cfg, body.Model, finish) {
			fail(w, http.StatusConflict, "already pulling that model")
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
		return
	}
	// Loading a large model can take minutes; finish even if the browser leaves.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
	defer cancel()
	c := ollama.New(cfg.URL)
	do := c.Unload
	if action == "load" {
		do = c.Load
	}
	err := do(ctx, body.Model)
	finish(err)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	s.hub.Poll(ctx)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) record(e auditEntry) error {
	e.Time = time.Now()
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(s.opts.AuditPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// audit returns the latest entries, newest first.
func (s *server) audit(w http.ResponseWriter, r *http.Request) {
	if !s.auth.Valid(r) {
		fail(w, http.StatusUnauthorized, "log in first")
		return
	}
	s.mu.Lock()
	b, err := os.ReadFile(s.opts.AuditPath)
	s.mu.Unlock()
	if err != nil && !os.IsNotExist(err) {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := []json.RawMessage{}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i := len(lines) - 1; i >= 0 && len(out) < 200; i-- {
		if json.Valid([]byte(lines[i])) {
			out = append(out, json.RawMessage(lines[i]))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

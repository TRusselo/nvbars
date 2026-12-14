package hub

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TRusselo/nvbars/internal/apikeys"
	"github.com/TRusselo/nvbars/internal/auth"
	"github.com/TRusselo/nvbars/internal/metrics"
	"github.com/TRusselo/nvbars/internal/ollama"
	"github.com/TRusselo/nvbars/internal/settings"
)

// Options configure the HTTP server.
type Options struct {
	WorkloadActions bool           // tier 1: unload, load, pull. Off unless set.
	AuditPath       string         // JSON lines; every action is appended
	UI              fs.FS          // static web UI, may be nil
	Keys            *apikeys.Store // API keys; nil means none can be made
}

type server struct {
	hub  *Hub
	auth *auth.Auth
	opts Options
	mu   sync.Mutex // guards the audit file
}

// NewServer returns the hub's HTTP API and UI.
func NewServer(h *Hub, a *auth.Auth, o Options) http.Handler {
	if o.Keys == nil {
		o.Keys, _ = apikeys.Open("")
	}
	s := &server{hub: h, auth: a, opts: o}
	h.enableAuto(o.WorkloadActions, func(instance, model, result string) {
		s.record(auditEntry{From: "auto-reload", Action: "reload", Instance: instance, Model: model, Result: result})
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/snapshot", s.viewer(s.snapshot))
	mux.HandleFunc("GET /api/v1/history", s.viewer(s.history))
	mux.HandleFunc("GET /api/v1/lint", s.viewer(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, h.State().Lint)
	}))
	mux.HandleFunc("GET /metrics", s.viewer(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		metrics.Write(w, h.Snapshots()...)
		metrics.WriteInstances(w, h.State().Instances)
	}))
	mux.HandleFunc("GET /api/v1/events", s.viewer(s.events))
	mux.HandleFunc("GET /api/v1/settings", s.viewer(s.getSettings))
	mux.HandleFunc("GET /api/v1/keys", s.listKeys)
	mux.HandleFunc("POST /api/v1/keys", s.createKey)
	mux.HandleFunc("DELETE /api/v1/keys/{id}", s.deleteKey)
	mux.HandleFunc("GET /api/v1/whoami", func(w http.ResponseWriter, r *http.Request) {
		// Tells the login screen whether viewing is locked, and lets a
		// program check its key.
		who, ok := s.caller(r, apikeys.Read)
		writeJSON(w, http.StatusOK, map[string]any{"viewer": ok, "as": who, "authed": s.auth.Valid(r), "locked": s.locked()})
	})
	mux.HandleFunc("PUT /api/v1/settings", s.putSettings)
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

// locked reports whether viewing needs a login or a key. It is only enforced
// when a password exists, so nobody can lock themselves out.
func (s *server) locked() bool {
	return s.auth.Enabled() && s.hub.Settings().Get().RequireKey
}

// caller says who is asking and whether they may do what need asks for: a
// logged-in browser may do anything; an API key only what its scope covers.
func (s *server) caller(r *http.Request, need string) (string, bool) {
	from, _, _ := net.SplitHostPort(r.RemoteAddr)
	if s.auth.Valid(r) {
		return from, true
	}
	if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		if k, ok := s.opts.Keys.Check(strings.TrimSpace(bearer)); ok && k.Allows(need) {
			return "key " + k.Name + " from " + from, true
		}
		return from, false
	}
	return from, need == apikeys.Read && !s.locked()
}

// viewer guards a read-only handler.
func (s *server) viewer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.caller(r, apikeys.Read); !ok {
			fail(w, http.StatusUnauthorized, "log in or send an API key")
			return
		}
		next(w, r)
	}
}

func (s *server) listKeys(w http.ResponseWriter, r *http.Request) {
	if !s.auth.Valid(r) {
		fail(w, http.StatusUnauthorized, "log in first")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": s.opts.Keys.List(), "persistent": s.opts.Keys.Persistent()})
}

func (s *server) createKey(w http.ResponseWriter, r *http.Request) {
	if !s.auth.Valid(r) {
		fail(w, http.StatusUnauthorized, "log in first")
		return
	}
	var body struct{ Name, Scope string }
	if !readJSON(w, r, &body) {
		return
	}
	k, secret, err := s.opts.Keys.Create(body.Name, body.Scope)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	from, _, _ := net.SplitHostPort(r.RemoteAddr)
	s.record(auditEntry{From: from, Action: "key created", Model: k.Name + " (" + k.Scope + ")"})
	writeJSON(w, http.StatusOK, map[string]any{"key": k, "secret": secret})
}

func (s *server) deleteKey(w http.ResponseWriter, r *http.Request) {
	if !s.auth.Valid(r) {
		fail(w, http.StatusUnauthorized, "log in first")
		return
	}
	if err := s.opts.Keys.Delete(r.PathValue("id")); err != nil {
		fail(w, http.StatusNotFound, "no such key")
		return
	}
	from, _, _ := net.SplitHostPort(r.RemoteAddr)
	s.record(auditEntry{From: from, Action: "key revoked", Model: r.PathValue("id")})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) snapshot(w http.ResponseWriter, r *http.Request) {
	// The snapshot is public. The preferences in it are display options only.
	p := s.hub.Settings().Get()
	writeJSON(w, http.StatusOK, struct {
		State
		Locked       bool  `json:"locked"`
		Authed       bool  `json:"authed"`
		LoginEnabled bool  `json:"loginEnabled"`
		Actions      bool  `json:"actions"`
		Prefs        prefs `json:"prefs"`
	}{s.hub.State(), s.locked(), s.auth.Valid(r), s.auth.Enabled(), s.opts.WorkloadActions,
		prefs{HistoryMinutes: p.HistoryMinutes, Sort: p.Sort, ShowStopped: p.ShowStopped, AutoReload: p.AutoReload && s.opts.WorkloadActions, UnraidURL: p.UnraidURL}})
}

type prefs struct {
	HistoryMinutes int    `json:"historyMinutes"`
	Sort           string `json:"sort"`
	ShowStopped    bool   `json:"showStopped"`
	AutoReload     bool   `json:"autoReload"` // on, and actions are allowed
	UnraidURL      string `json:"unraidUrl"`
}

// history returns samples averaged into time-aligned buckets. With ?gpu= it
// is one card's list; without, an object of lists by card UUID.
// ?minutes= limits how far back (default: the configured history), ?points=
// caps the number of points (default 240).
func (s *server) history(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	minutes := intParam(q.Get("minutes"), s.hub.Settings().Get().HistoryMinutes, 1, 1440)
	points := intParam(q.Get("points"), 240, 10, 1000)
	if gpu := q.Get("gpu"); gpu != "" {
		writeJSON(w, http.StatusOK, s.hub.History(gpu, minutes, points))
		return
	}
	writeJSON(w, http.StatusOK, s.hub.HistoryAll(minutes, points))
}

func intParam(v string, def, lo, hi int) int {
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return min(max(n, lo), hi)
}

// events lists what happened to models, newest first.
func (s *server) events(w http.ResponseWriter, r *http.Request) {
	limit := intParam(r.URL.Query().Get("limit"), 200, 1, 2000)
	writeJSON(w, http.StatusOK, s.hub.Events().List(limit))
}

// getSettings returns the settings. Ollama URLs may be internal addresses, so
// only a logged-in viewer sees them.
func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	cur := s.hub.Settings().Get()
	if !s.auth.Valid(r) {
		cur = cur.Redacted()
	}
	writeJSON(w, http.StatusOK, struct {
		settings.Settings
		Persistent bool             `json:"persistent"`
		Fixed      []InstanceConfig `json:"fixed"` // set in the container's configuration; not editable here
		Editable   bool             `json:"editable"`
	}{cur, s.hub.Settings().Persistent(), redactURLs(s.hub.static, s.auth.Valid(r)), s.auth.Valid(r)})
}

func redactURLs(in []InstanceConfig, show bool) []InstanceConfig {
	out := slices.Clone(in)
	if out == nil {
		out = []InstanceConfig{}
	}
	for i := range out {
		if !show {
			out[i].URL = ""
		}
	}
	return out
}

// putSettings changes the settings listed in the request and leaves the rest.
func (s *server) putSettings(w http.ResponseWriter, r *http.Request) {
	if !s.auth.Valid(r) {
		fail(w, http.StatusUnauthorized, "log in first")
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		fail(w, http.StatusUnsupportedMediaType, "send application/json")
		return
	}
	var body settings.Settings
	var present map[string]json.RawMessage
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil || json.Unmarshal(raw, &present) != nil || json.Unmarshal(raw, &body) != nil {
		fail(w, http.StatusBadRequest, "bad JSON")
		return
	}
	for _, e := range body.Ollama {
		if slices.ContainsFunc(s.hub.static, func(c InstanceConfig) bool { return c.Name == e.Name }) {
			fail(w, http.StatusConflict, e.Name+" is already set in the container's configuration")
			return
		}
	}
	got, err := s.hub.Settings().Update(func(c *settings.Settings) {
		if _, ok := present["historyMinutes"]; ok {
			c.HistoryMinutes = body.HistoryMinutes
		}
		if _, ok := present["eventDays"]; ok {
			c.EventDays = body.EventDays
		}
		if _, ok := present["sort"]; ok {
			c.Sort = body.Sort
		}
		if _, ok := present["autoReload"]; ok {
			c.AutoReload = body.AutoReload
		}
		if _, ok := present["showStopped"]; ok {
			c.ShowStopped = body.ShowStopped
		}
		if _, ok := present["unraidUrl"]; ok {
			c.UnraidURL = strings.TrimRight(strings.TrimSpace(body.UnraidURL), "/")
		}
		if _, ok := present["requireKey"]; ok {
			c.RequireKey = body.RequireKey
		}
		if _, ok := present["ollama"]; ok {
			c.Ollama = body.Ollama
		}
		for k, v := range body.Colors { // "" forgets a colour
			c.Colors[k] = v
		}
	})
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, got)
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
	from, ok := s.caller(r, apikeys.Actions)
	if !ok {
		fail(w, http.StatusUnauthorized, "log in first, or send an API key that allows actions")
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
	s.hub.noteAction(cfg.Name, body.Model, action)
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

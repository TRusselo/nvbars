// Package auth handles the single admin login that guards actions.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"sync"
	"time"
)

const (
	cookie   = "nvbars_session"
	lifetime = 12 * time.Hour
)

// Auth keeps sessions in memory; a restart logs everyone out.
type Auth struct {
	password string

	mu       sync.Mutex
	sessions map[string]time.Time
	guess    sync.Mutex // serialises failed attempts to slow guessing
}

// New returns an Auth for password. An empty password disables login.
func New(password string) *Auth {
	return &Auth{password: password, sessions: map[string]time.Time{}}
}

// Enabled reports whether a password is set.
func (a *Auth) Enabled() bool { return a.password != "" }

// Login sets a session cookie if password is right.
func (a *Auth) Login(w http.ResponseWriter, password string) bool {
	want, got := sha256.Sum256([]byte(a.password)), sha256.Sum256([]byte(password))
	if !a.Enabled() || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
		a.guess.Lock()
		defer a.guess.Unlock()
		time.Sleep(500 * time.Millisecond)
		return false
	}
	token := rand.Text()
	a.mu.Lock()
	a.sessions[token] = time.Now().Add(lifetime)
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(lifetime.Seconds())})
	return true
}

// Valid reports whether r carries a live session.
func (a *Auth) Valid(r *http.Request) bool {
	c, err := r.Cookie(cookie)
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.sessions[c.Value]
	if ok && time.Now().After(exp) {
		delete(a.sessions, c.Value)
		return false
	}
	return ok
}

// Logout ends the session.
func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookie); err == nil {
		a.mu.Lock()
		delete(a.sessions, c.Value)
		a.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: cookie, Path: "/", MaxAge: -1})
}

package hub

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/TRusselo/nvbars/internal/model"
)

const agentPath = "/api/v1/agent/snapshot"

// AgentHandler serves one host's snapshot to a hub that knows the token.
func AgentHandler(src Source, token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+agentPath, func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			fail(w, http.StatusUnauthorized, "bad token")
			return
		}
		s, err := src.Snapshot(r.Context())
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, s)
	})
	return mux
}

type remote struct{ name, url, token string }

// Remote is a Source backed by another machine's agent.
func Remote(name, url, token string) Source {
	return remote{name, strings.TrimRight(url, "/"), token}
}

func (r remote) Name() string { return r.name }

func (r remote) Snapshot(ctx context.Context) (model.Snapshot, error) {
	var s model.Snapshot
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.url+agentPath, nil)
	if err != nil {
		return s, err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return s, fmt.Errorf("agent unreachable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return s, fmt.Errorf("agent answered %s", res.Status)
	}
	if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
		return s, fmt.Errorf("bad reply from agent: %w", err)
	}
	s.Host = r.name // the hub's name for the host wins
	return s, nil
}

package hub

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

// do sends a request with an optional bearer key, using the fixture's cookies.
func (f fixture) do(t *testing.T, method, path, body, key string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, f.url+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := f.client
	if key != "" {
		client = http.DefaultClient // no session cookie
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (f fixture) makeKey(t *testing.T, scope string) string {
	t.Helper()
	code, out := f.do(t, "POST", "/api/v1/keys", `{"name":"test `+scope+`","scope":"`+scope+`"}`, "")
	if code != http.StatusOK {
		t.Fatalf("create key: %d %v", code, out)
	}
	return out["secret"].(string)
}

func TestKeysNeedLogin(t *testing.T) {
	f := setup(t, true)
	if code, _ := f.do(t, "POST", "/api/v1/keys", `{"name":"x","scope":"read"}`, ""); code != http.StatusUnauthorized {
		t.Errorf("create without login: %d", code)
	}
	if code, _ := f.do(t, "GET", "/api/v1/keys", "", ""); code != http.StatusUnauthorized {
		t.Errorf("list without login: %d", code)
	}
	f.post(t, "/api/v1/login", `{"password":"secret"}`)
	key := f.makeKey(t, "actions")
	// A key cannot manage keys or settings: only a logged-in person can.
	if code, _ := f.do(t, "POST", "/api/v1/keys", `{"name":"y","scope":"read"}`, key); code != http.StatusUnauthorized {
		t.Errorf("key made a key: %d", code)
	}
	if code, _ := f.do(t, "PUT", "/api/v1/settings", `{"sort":"name"}`, key); code != http.StatusUnauthorized {
		t.Errorf("key changed settings: %d", code)
	}
}

func TestKeyScopes(t *testing.T) {
	f := setup(t, true)
	f.post(t, "/api/v1/login", `{"password":"secret"}`)
	read, act := f.makeKey(t, "read"), f.makeKey(t, "actions")

	if code, _ := f.do(t, "POST", "/api/v1/actions/unload", unload, read); code != http.StatusUnauthorized {
		t.Errorf("read key ran an action: %d", code)
	}
	if f.posts.Load() != 0 {
		t.Fatal("an action reached ollama")
	}
	if code, _ := f.do(t, "POST", "/api/v1/actions/unload", unload, act); code != http.StatusOK {
		t.Errorf("actions key refused: %d", code)
	}
	if f.posts.Load() != 1 {
		t.Error("action did not reach ollama")
	}
	b, _ := os.ReadFile(f.audit)
	if !strings.Contains(string(b), "key test actions") {
		t.Errorf("audit does not name the key: %s", b)
	}
	if code, _ := f.do(t, "POST", "/api/v1/actions/unload", unload, "nvb_wrong"); code != http.StatusUnauthorized {
		t.Errorf("bad key: %d", code)
	}
}

func TestRequireKeyLocksViewing(t *testing.T) {
	f := setup(t, false)
	anon := fixture{url: f.url, client: http.DefaultClient}
	if code, _ := anon.do(t, "GET", "/api/v1/snapshot", "", ""); code != http.StatusOK {
		t.Fatalf("open by default: %d", code)
	}
	f.post(t, "/api/v1/login", `{"password":"secret"}`)
	read := f.makeKey(t, "read")
	if code, _ := f.do(t, "PUT", "/api/v1/settings", `{"requireKey":true}`, ""); code != http.StatusOK {
		t.Fatalf("turn on: %d", code)
	}
	for _, p := range []string{"/api/v1/snapshot", "/api/v1/history", "/api/v1/events", "/metrics"} {
		if code, _ := anon.do(t, "GET", p, "", ""); code != http.StatusUnauthorized {
			t.Errorf("%s without key: %d", p, code)
		}
		if code, _ := anon.do(t, "GET", p, "", read); code != http.StatusOK {
			t.Errorf("%s with read key: %d", p, code)
		}
		if code, _ := f.do(t, "GET", p, "", ""); code != http.StatusOK {
			t.Errorf("%s logged in: %d", p, code)
		}
	}
	// The login screen must still work.
	if code, out := anon.do(t, "GET", "/api/v1/whoami", "", ""); code != http.StatusOK || out["locked"] != true || out["viewer"] != false {
		t.Errorf("whoami: %d %v", code, out)
	}
	// Revoke: the key stops working at once.
	_, list := f.do(t, "GET", "/api/v1/keys", "", "")
	for _, k := range list["keys"].([]any) {
		id := k.(map[string]any)["id"].(string)
		if code, _ := f.do(t, "DELETE", "/api/v1/keys/"+id, "", ""); code != http.StatusOK {
			t.Fatalf("revoke: %d", code)
		}
	}
	if code, _ := anon.do(t, "GET", "/api/v1/snapshot", "", read); code != http.StatusUnauthorized {
		t.Errorf("revoked key still works: %d", code)
	}
}

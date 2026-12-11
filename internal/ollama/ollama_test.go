package ollama

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ps":
			io.WriteString(w, `{"models":[{"name":"llmvision/glimpse-v1:latest","size":4577460793,"size_vram":2936086200,"expires_at":"2319-03-22T21:54:30.801921102Z"}]}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"llama3.2:latest","size":2019393189}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New(srv.URL + "/")
	loaded, err := c.Loaded(context.Background())
	if err != nil || len(loaded) != 1 || loaded[0].SizeVRAM != 2936086200 || loaded[0].ExpiresAt.Year() != 2319 {
		t.Fatalf("loaded = %+v, %v", loaded, err)
	}
	dl, err := c.Downloaded(context.Background())
	if err != nil || len(dl) != 1 || dl[0].Name != "llama3.2:latest" {
		t.Fatalf("downloaded = %+v, %v", dl, err)
	}
}

func TestLoadUnload(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		b, _ := json.Marshal(body)
		got = append(got, r.URL.Path+" "+string(b))
		if body["model"] == "nomic" && r.URL.Path == "/api/generate" {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":"\"nomic\" does not support generate"}`)
			return
		}
		io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	c := New(srv.URL)
	ctx := context.Background()
	for _, err := range []error{c.Unload(ctx, "m"), c.Load(ctx, "m"), c.Unload(ctx, "nomic")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		`/api/generate {"keep_alive":0,"model":"m"}`,
		`/api/generate {"model":"m"}`,
		`/api/generate {"keep_alive":0,"model":"nomic"}`,
		`/api/embed {"input":"","keep_alive":0,"model":"nomic"}`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestPull(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"status":"pulling manifest"}`+"\n"+`{"status":"pulling abc","total":200,"completed":50}`+"\n"+`{"status":"success"}`+"\n")
	}))
	defer srv.Close()
	var seen []Progress
	if err := New(srv.URL).Pull(context.Background(), "m", func(p Progress) { seen = append(seen, p) }); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 || seen[1].Percent() != 25 || seen[2].Status != "success" {
		t.Errorf("progress = %+v", seen)
	}
}

func TestPullError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"status":"pulling manifest"}`+"\n"+`{"error":"file does not exist"}`+"\n")
	}))
	defer srv.Close()
	err := New(srv.URL).Pull(context.Background(), "nope", func(Progress) {})
	if err == nil || !strings.Contains(err.Error(), "file does not exist") {
		t.Errorf("err = %v", err)
	}
}

package unraid

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNormalise(t *testing.T) {
	for in, want := range map[string]string{
		"nginx":                                  "library/nginx:latest",
		"docker.io/ollama/ollama":                "ollama/ollama:latest",
		"ghcr.io/blakeblackshear/frigate:stable": "ghcr.io/blakeblackshear/frigate:stable",
		"binhex/arch-krusader:latest":            "binhex/arch-krusader:latest",
		"localhost:5000/thing":                   "localhost:5000/thing:latest",
	} {
		if got := Normalise(in); got != want {
			t.Errorf("Normalise(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUpdate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "unraid-update-status.json")
	os.WriteFile(path, []byte(`{"ollama/ollama:latest":{"local":"sha256:a","remote":"sha256:b","status":"false"},
		"library/nginx:latest":{"status":"true"},"x/unknown:latest":{"status":"undef"}}`), 0o644)
	i := &Info{UpdateStatus: path}
	for img, want := range map[string]string{
		"ollama/ollama": "available", "nginx": "current", "x/unknown": "", "other/thing": "",
		"ollama/ollama@sha256:abc": "",
	} {
		if got := i.Update(img); got != want {
			t.Errorf("Update(%q) = %q, want %q", img, got, want)
		}
	}
	// A rewritten file is read again.
	os.WriteFile(path, []byte(`{"ollama/ollama:latest":{"status":"true"}}`), 0o644)
	os.Chtimes(path, time.Now().Add(time.Minute), time.Now().Add(time.Minute))
	if got := i.Update("ollama/ollama"); got != "current" {
		t.Errorf("after rewrite: %q", got)
	}
	var none *Info
	if none.Update("nginx") != "" || (&Info{}).Update("nginx") != "" {
		t.Error("no file should mean unknown")
	}
}

func TestTemplate(t *testing.T) {
	if got := (&Info{}).Template("ollama", "dockerman"); got != TemplatesDir+"/my-ollama.xml" {
		t.Errorf("convention: %q", got)
	}
	if got := (&Info{}).Template("ollama", "composeman"); got != "" {
		t.Errorf("compose container got a template: %q", got)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "my-Frigate NVR.xml"), []byte(`<?xml version="1.0"?><Container version="2"><Name>frigate</Name></Container>`), 0o644)
	i := &Info{Templates: dir}
	if got := i.Template("frigate", "dockerman"); got != TemplatesDir+"/my-Frigate NVR.xml" {
		t.Errorf("by <Name>: %q", got)
	}
	if got := i.Template("missing", "dockerman"); got != "" {
		t.Errorf("missing: %q", got)
	}
}

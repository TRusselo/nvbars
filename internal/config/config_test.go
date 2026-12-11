package config

import (
	"os"
	"path/filepath"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaultsAreReadOnly(t *testing.T) {
	c, err := Load("", env(nil))
	if err != nil || c.Actions.Workload || c.Password != "" || c.Mode != "both" {
		t.Errorf("%+v, %v", c, err)
	}
}

func TestEnv(t *testing.T) {
	c, err := Load("", env(map[string]string{
		"NVBARS_OLLAMA":  "ollama,http://a:11434,ollama; far,http://b:11434",
		"NVBARS_AGENTS":  "desk,http://desk:9800,tok",
		"NVBARS_ACTIONS": "true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Ollama) != 2 || c.Ollama[0].Container != "ollama" || c.Ollama[1].URL != "http://b:11434" {
		t.Errorf("ollama = %+v", c.Ollama)
	}
	if len(c.Agents) != 1 || c.Agents[0].Token != "tok" || !c.Actions.Workload {
		t.Errorf("%+v", c)
	}
}

func TestInvalid(t *testing.T) {
	for _, m := range []map[string]string{
		{"NVBARS_MODE": "agent"}, // no token
		{"NVBARS_MODE": "server"},
		{"NVBARS_OLLAMA": "just-a-name"},
		{"NVBARS_ACTIONS": "yes please"},
	} {
		if _, err := Load("", env(m)); err == nil {
			t.Errorf("accepted %v", m)
		}
	}
}

func TestExampleFileParses(t *testing.T) {
	c, err := Load("../../docs/config.example.yaml", env(nil))
	if err != nil || len(c.Ollama) == 0 || len(c.Agents) == 0 {
		t.Errorf("%+v, %v", c, err)
	}
}

func TestUnknownKeyRejected(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte("actons:\n  workload: true\n"), 0o600)
	if _, err := Load(p, env(nil)); err == nil {
		t.Error("typo accepted")
	}
}

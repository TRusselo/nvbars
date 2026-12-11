package procmap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContainerID(t *testing.T) {
	id := strings.Repeat("a6", 32)
	cases := map[string]string{
		"0::/docker/" + id + "\n":                          id, // cgroup v2, host cgroupns
		"0::/../" + id + "\n":                              id, // seen from inside another container
		"0::/system.slice/docker-" + id + ".scope\n":       id, // systemd driver
		"12:pids:/docker/" + id + "\n1:name=systemd:/\n":   id, // cgroup v1
		"0::/user.slice/user-1000.slice/session-2.scope\n": "",
		"0::/\n": "",
		"":       "",
	}
	for in, want := range cases {
		if got := ContainerID(in); got != want {
			t.Errorf("ContainerID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLookup(t *testing.T) {
	fixture, err := os.ReadFile("../../testdata/unraid/cgroup-docker-v2")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "42"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "42", "cgroup"), fixture, 0o644); err != nil {
		t.Fatal(err)
	}
	r := Resolver{ProcRoot: root}
	if got := r.Lookup(42); got != strings.Repeat("a6", 32) {
		t.Errorf("Lookup(42) = %q", got)
	}
	if got := r.Lookup(43); got != "" {
		t.Errorf("Lookup of missing pid = %q, want empty", got)
	}
}

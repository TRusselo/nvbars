package sysinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRead(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "stat", "cpu  100 0 100 800 0 0 0 0 0 0\ncpu0 50 0 50 400 0 0 0 0 0 0\ncpu1 50 0 50 400 0 0 0 0 0 0\n")
	write(t, dir, "loadavg", "1.50 1.00 0.50 1/100 1234\n")
	write(t, dir, "meminfo", "MemTotal: 1000 kB\nMemFree: 100 kB\nMemAvailable: 400 kB\nSwapTotal: 200 kB\nSwapFree: 150 kB\n")
	r := &Reader{Root: dir}
	s, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	if s.CPU != -1 || s.Cores != 2 || s.Load1 != 1.5 {
		t.Fatalf("first read: %+v", s)
	}
	if s.MemTotal != 1000*1024 || s.MemUsed != 600*1024 || s.SwapUsed != 50*1024 {
		t.Fatalf("memory: %+v", s)
	}
	// 100 more busy jiffies, 100 more idle: 50%.
	write(t, dir, "stat", "cpu  150 0 150 900 0 0 0 0 0 0\ncpu0 75 0 75 450 0 0 0 0 0 0\ncpu1 75 0 75 450 0 0 0 0 0 0\n")
	s, _ = r.Read()
	if s.CPU < 49.9 || s.CPU > 50.1 {
		t.Fatalf("cpu = %v, want 50", s.CPU)
	}
}

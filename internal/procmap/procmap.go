// Package procmap maps a host PID to the container that owns it.
package procmap

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

// A container ID is 64 hex characters, wherever it sits in the cgroup path:
// /docker/<id>, /system.slice/docker-<id>.scope, or /../<id> when read from
// inside another container's cgroup namespace.
var idRe = regexp.MustCompile(`[0-9a-f]{64}`)

// ContainerID returns the container ID named in the contents of a
// /proc/<pid>/cgroup file, or "" if the process is not in a container.
func ContainerID(cgroup string) string {
	m := idRe.FindAllString(cgroup, -1)
	if len(m) == 0 {
		return ""
	}
	return m[len(m)-1]
}

// Resolver reads cgroup files under ProcRoot (normally /proc).
type Resolver struct{ ProcRoot string }

// Lookup returns the container ID for pid, or "" for host or vanished processes.
func (r Resolver) Lookup(pid uint32) string {
	b, err := os.ReadFile(filepath.Join(r.ProcRoot, strconv.FormatUint(uint64(pid), 10), "cgroup"))
	if err != nil {
		return ""
	}
	return ContainerID(string(b))
}

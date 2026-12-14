// Package model holds the JSON shapes shared by the agent, hub and UI.
package model

import (
	"time"

	"github.com/TRusselo/nvbars/internal/gpu"
	"github.com/TRusselo/nvbars/internal/ollama"
)

// HostName is the workload name for processes that are not in a container.
const HostName = "host"

// Snapshot is what one agent reports.
type Snapshot struct {
	Host       string         `json:"host"`
	Time       time.Time      `json:"time"`
	GPUs       []GPU          `json:"gpus"`
	System     *System        `json:"system,omitempty"`     // nil if the host's CPU and memory could not be read
	Containers []ContainerUse `json:"containers,omitempty"` // running containers, with what they use of the host
	Warnings   []string       `json:"warnings,omitempty"`
}

// System is the host's CPU and memory.
type System struct {
	CPU       float64 `json:"cpu"` // percent of all cores, 0-100; -1 until two readings exist
	Cores     int     `json:"cores"`
	Load1     float64 `json:"load1"`
	MemTotal  uint64  `json:"memTotal"`
	MemUsed   uint64  `json:"memUsed"` // total minus available, so file cache does not count
	SwapTotal uint64  `json:"swapTotal"`
	SwapUsed  uint64  `json:"swapUsed"`
}

// ContainerUse is one running container's share of the host.
type ContainerUse struct {
	Name  string `json:"name"`
	Image string `json:"image,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Links
	CPU float64 `json:"cpu"` // percent of all cores, 0-100; -1 until two readings exist
	Mem uint64  `json:"mem"` // bytes, without file cache
}

// GPU is a card plus who is using it and who could.
type GPU struct {
	gpu.Device
	Overhead  uint64     `json:"overhead"` // used memory not owned by any process
	Workloads []Workload `json:"workloads"`
	Assigned  []Assigned `json:"assigned"`
}

// Workload is one container's current use of a card.
type Workload struct {
	Name     string `json:"name"`
	Mem      uint64 `json:"mem"`
	SM       int    `json:"sm"`
	Enc      int    `json:"enc"`
	Dec      int    `json:"dec"`
	Sessions int    `json:"sessions"`
	Procs    int    `json:"procs"`
}

// Assigned is a container that can use a card.
type Assigned struct {
	Name    string `json:"name"`
	Via     string `json:"via"` // "all", "UUID", "index N", "count N", "host" or "unlisted"
	Icon    string `json:"icon,omitempty"`
	Image   string `json:"image,omitempty"`
	Running bool   `json:"running"` // false for a stopped container that is set up to use the card
	Active  bool   `json:"active"`
	Links
}

// Links are the Unraid extras for a container, when known.
type Links struct {
	WebUI    string `json:"webui,omitempty"`    // may contain [IP], meaning the server's own address
	Template string `json:"template,omitempty"` // path of its Unraid template, for the editor link
	Update   string `json:"update,omitempty"`   // "available" or "current", from Unraid's last check
}

// Instance is one Ollama server and its models.
type Instance struct {
	Name       string         `json:"name"`
	Source     string         `json:"source,omitempty"` // "env" if set in the container's configuration, "settings" if added in the UI
	Host       string         `json:"host,omitempty"`
	Container  string         `json:"container,omitempty"`
	GPU        string         `json:"gpu,omitempty"` // UUID of the card it runs on, if known
	OK         bool           `json:"ok"`
	Error      string         `json:"error,omitempty"`
	Loaded     []ollama.Model `json:"loaded"`
	Downloaded []ollama.Model `json:"downloaded"`
}

// Finding is one configuration check result.
type Finding struct {
	Level   string `json:"level"` // "warn" or "info"
	Subject string `json:"subject"`
	Message string `json:"message"` // continues the sentence after Subject
}

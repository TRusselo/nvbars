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
	Host     string    `json:"host"`
	Time     time.Time `json:"time"`
	GPUs     []GPU     `json:"gpus"`
	Warnings []string  `json:"warnings,omitempty"`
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
	Name   string `json:"name"`
	Via    string `json:"via"` // "all", "UUID", "index N", "count N", "host" or "unlisted"
	Icon   string `json:"icon,omitempty"`
	Active bool   `json:"active"`
}

// Instance is one Ollama server and its models.
type Instance struct {
	Name       string         `json:"name"`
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

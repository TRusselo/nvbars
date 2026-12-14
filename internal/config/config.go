// Package config loads settings from a YAML file, then environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/TRusselo/nvbars/internal/hub"
)

// Agent is another host's agent.
type Agent struct {
	Name  string `yaml:"name"`
	URL   string `yaml:"url"`
	Token string `yaml:"token"`
}

// Config is all of nvbars' settings.
type Config struct {
	Mode               string               `yaml:"mode"` // agent, hub or both
	Listen             string               `yaml:"listen"`
	Host               string               `yaml:"host"`  // this machine's name in the UI
	Token              string               `yaml:"token"` // hubs must send this to read our agent
	Password           string               `yaml:"password"`
	DockerSocket       string               `yaml:"docker_socket"`
	AuditLog           string               `yaml:"audit_log"`
	SettingsFile       string               `yaml:"settings_file"`        // options changed in the UI; empty keeps them in memory
	KeysFile           string               `yaml:"keys_file"`            // API keys (hashed); default: apikeys.json next to the settings file
	UnraidTemplates    string               `yaml:"unraid_templates"`     // mounted templates-user folder, for links to the template editor
	UnraidUpdateStatus string               `yaml:"unraid_update_status"` // mounted unraid-update-status.json, for update badges
	EventsLog          string               `yaml:"events_log"`           // model load/unload history; empty keeps it in memory
	Interval           time.Duration        `yaml:"interval"`
	Agents             []Agent              `yaml:"agents"`
	Ollama             []hub.InstanceConfig `yaml:"ollama"`
	Actions            struct {
		Workload bool `yaml:"workload"` // unload, load, pull
	} `yaml:"actions"`
}

// Load reads path (if not empty), applies NVBARS_* variables, and checks the result.
func Load(path string, getenv func(string) string) (Config, error) {
	c := Config{Mode: "both", Listen: ":9800", DockerSocket: "/var/run/docker.sock", AuditLog: "audit.jsonl", Interval: 2 * time.Second}
	if path != "" {
		f, err := os.Open(path)
		if err != nil {
			return c, err
		}
		defer f.Close()
		d := yaml.NewDecoder(f)
		d.KnownFields(true) // a typo in a safety setting should not pass silently
		if err := d.Decode(&c); err != nil {
			return c, fmt.Errorf("%s: %w", path, err)
		}
	}
	for name, dst := range map[string]*string{
		"NVBARS_MODE": &c.Mode, "NVBARS_LISTEN": &c.Listen, "NVBARS_HOST": &c.Host,
		"NVBARS_TOKEN": &c.Token, "NVBARS_PASSWORD": &c.Password,
		"NVBARS_DOCKER_SOCKET": &c.DockerSocket, "NVBARS_AUDIT_LOG": &c.AuditLog,
		"NVBARS_SETTINGS": &c.SettingsFile, "NVBARS_KEYS": &c.KeysFile,
		"NVBARS_UNRAID_TEMPLATES": &c.UnraidTemplates, "NVBARS_UNRAID_UPDATE_STATUS": &c.UnraidUpdateStatus, "NVBARS_EVENTS_LOG": &c.EventsLog,
	} {
		if v := getenv(name); v != "" {
			*dst = v
		}
	}
	if v := getenv("NVBARS_ACTIONS"); v != "" {
		on, err := strconv.ParseBool(v)
		if err != nil {
			return c, fmt.Errorf("NVBARS_ACTIONS must be true or false, not %q", v)
		}
		c.Actions.Workload = on
	}
	// NVBARS_OLLAMA="name,url[,container[,host]];..."
	for _, f := range list(getenv("NVBARS_OLLAMA")) {
		if len(f) < 2 || len(f) > 4 {
			return c, fmt.Errorf("NVBARS_OLLAMA entries are name,url[,container[,host]]")
		}
		f = append(f, "", "")
		c.Ollama = append(c.Ollama, hub.InstanceConfig{Name: f[0], URL: f[1], Container: f[2], Host: f[3]})
	}
	// NVBARS_AGENTS="name,url,token;..."
	for _, f := range list(getenv("NVBARS_AGENTS")) {
		if len(f) != 3 {
			return c, fmt.Errorf("NVBARS_AGENTS entries are name,url,token")
		}
		c.Agents = append(c.Agents, Agent{Name: f[0], URL: f[1], Token: f[2]})
	}

	switch c.Mode {
	case "agent":
		if c.Token == "" {
			return c, fmt.Errorf("agent mode needs a token (NVBARS_TOKEN)")
		}
	case "hub", "both":
	default:
		return c, fmt.Errorf("mode must be agent, hub or both, not %q", c.Mode)
	}
	if c.Interval < time.Second {
		return c, fmt.Errorf("interval must be at least 1s")
	}
	if c.Host == "" {
		c.Host, _ = os.Hostname()
	}
	return c, nil
}

func list(v string) [][]string {
	var out [][]string
	for _, entry := range strings.Split(v, ";") {
		if entry = strings.TrimSpace(entry); entry == "" {
			continue
		}
		fields := strings.Split(entry, ",")
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		out = append(out, fields)
	}
	return out
}

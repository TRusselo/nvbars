// Command nvbars shows which containers can use, and are using, each NVIDIA GPU.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata" // so TZ works in a minimal image

	"github.com/TRusselo/nvbars/internal/agent"
	"github.com/TRusselo/nvbars/internal/apikeys"
	"github.com/TRusselo/nvbars/internal/auth"
	"github.com/TRusselo/nvbars/internal/config"
	"github.com/TRusselo/nvbars/internal/demo"
	"github.com/TRusselo/nvbars/internal/docker"
	"github.com/TRusselo/nvbars/internal/events"
	"github.com/TRusselo/nvbars/internal/gpu"
	"github.com/TRusselo/nvbars/internal/hub"
	"github.com/TRusselo/nvbars/internal/metrics"
	"github.com/TRusselo/nvbars/internal/procmap"
	"github.com/TRusselo/nvbars/internal/settings"
	"github.com/TRusselo/nvbars/internal/sysinfo"
	"github.com/TRusselo/nvbars/internal/unraid"
	"github.com/TRusselo/nvbars/web"
)

// local adapts this machine's agent to a hub source.
type local struct{ *agent.Agent }

func (l local) Name() string { return l.Host }

func main() {
	configPath := flag.String("config", os.Getenv("NVBARS_CONFIG"), "YAML config file")
	mode := flag.String("mode", "", "agent, hub or both (default both)")
	listen := flag.String("listen", "", "address to listen on (default :9800)")
	demoMode := flag.Bool("demo", false, "serve sample data; needs no GPU or Docker (password: demo)")
	health := flag.Bool("health", false, "check that the nvbars on this machine answers, for Docker's HEALTHCHECK")
	flag.Parse()

	getenv := func(k string) string {
		if k == "NVBARS_MODE" && *mode != "" {
			return *mode
		}
		if k == "NVBARS_LISTEN" && *listen != "" {
			return *listen
		}
		return os.Getenv(k)
	}
	cfg, err := config.Load(*configPath, getenv)
	if err != nil {
		log.Fatal(err)
	}
	if *health {
		os.Exit(healthCheck(cfg.Listen))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var sources []hub.Source
	mux := http.NewServeMux()
	// Answers as long as the server runs; says nothing about the cards.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	switch {
	case *demoMode:
		d, err := demo.New()
		if err != nil {
			log.Fatal(err)
		}
		for _, a := range d.Agents {
			sources = append(sources, local{a})
		}
		cfg.Mode, cfg.Ollama, cfg.Password, cfg.Actions.Workload = "hub", d.Instances, "demo", true
		log.Print("demo mode: sample data, login password is \"demo\"")

	case cfg.Mode != "hub":
		nv, err := gpu.OpenNVML()
		if err != nil {
			log.Fatalf("%v (is the NVIDIA driver available? in Docker, use --gpus all)", err)
		}
		defer nv.Close()
		dc := docker.New(cfg.DockerSocket)
		go dc.Watch(ctx)
		stats := dc.NewStatsPoller(cfg.Interval * 2)
		go stats.Run(ctx)
		self := local{&agent.Agent{Host: cfg.Host, GPUs: nv, Docker: dc, Procs: procmap.Resolver{ProcRoot: "/proc"}, Usage: stats, System: sysinfo.New(),
			Unraid: &unraid.Info{Templates: existing(cfg.UnraidTemplates), UpdateStatus: existing(cfg.UnraidUpdateStatus)}}}
		sources = append(sources, self)
		mux.Handle("GET /api/v1/agent/", hub.AgentHandler(self, cfg.Token))
		if cfg.Mode == "agent" { // a hub serves /metrics for every host, and the models
			mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
				s, err := self.Snapshot(r.Context())
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "text/plain; version=0.0.4")
				metrics.Write(w, s)
			})
		}
	}

	if cfg.Mode != "agent" {
		for _, a := range cfg.Agents {
			sources = append(sources, hub.Remote(a.Name, a.URL, a.Token))
		}
		h := hub.New(sources, cfg.Ollama, cfg.Interval)
		prefs, err := settings.Open(cfg.SettingsFile)
		if err != nil {
			log.Fatal(err)
		}
		evlog, err := events.Open(cfg.EventsLog)
		if err != nil {
			log.Fatal(err)
		}
		h.UseStores(prefs, evlog)
		if cfg.SettingsFile == "" {
			log.Print("NVBARS_SETTINGS is not set, so changes made on the settings page are lost when nvbars restarts")
		}
		go h.Run(ctx)
		a := auth.New(cfg.Password)
		if cfg.Actions.Workload && !a.Enabled() {
			log.Print("actions are enabled but no password is set, so nobody can use them")
		}
		keysFile := cfg.KeysFile
		if keysFile == "" && cfg.SettingsFile != "" {
			keysFile = filepath.Join(filepath.Dir(cfg.SettingsFile), "apikeys.json")
		}
		keys, err := apikeys.Open(keysFile)
		if err != nil {
			log.Fatal(err)
		}
		mux.Handle("/", hub.NewServer(h, a, hub.Options{WorkloadActions: cfg.Actions.Workload, AuditPath: cfg.AuditLog, UI: web.FS(), Keys: keys}))
	}

	srv := &http.Server{Addr: cfg.Listen, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	log.Printf("nvbars %s mode listening on %s", cfg.Mode, cfg.Listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// existing returns path if something is there, else "". The Unraid mounts are
// optional, and an image default must not point at nothing.
func existing(path string) string {
	if path == "" {
		return ""
	}
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

// healthCheck asks the local server's /healthz and returns an exit code.
func healthCheck(listen string) int {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return 1
	}
	c := http.Client{Timeout: 3 * time.Second}
	res, err := c.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return 1
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

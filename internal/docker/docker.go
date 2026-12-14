// Package docker is a read-only client for the parts of the Docker API nvbars needs.
//
// Mounting the socket ":ro" does not stop API writes, so the guarantee is made
// here: the transport refuses every method except GET.
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TRusselo/nvbars/internal/assign"
)

const (
	iconLabel    = "net.unraid.docker.icon"
	webuiLabel   = "net.unraid.docker.webui"
	managedLabel = "net.unraid.docker.managed" // "dockerman" for containers from an Unraid template
	selfLabel    = "io.github.trusselo.nvbars" // set by our Dockerfile
)

// Container holds only what GPU attribution needs. Other env vars (which often
// carry secrets) are dropped as soon as they are read.
type Container struct {
	ID             string
	Name           string
	Image          string
	Icon           string
	WebUI          string // the Unraid web UI label with [PORT:n] filled in; [IP] is left for the viewer
	Managed        string // who manages it: "dockerman" (an Unraid template), "composeman", or ""
	Self           bool   // this is an nvbars container
	Running        bool
	Runtime        string
	Env            []string // NVIDIA_* only
	DeviceRequests []assign.DeviceRequest
}

// Client talks to the Docker daemon over its unix socket.
type Client struct {
	http   *http.Client
	stream *http.Client // no timeout, for the event stream
	mu     sync.Mutex
	cache  map[string]Container
	last   []Container // the last full list, in the daemon's order
	listed time.Time

	// While the event stream is connected, the container list is only
	// fetched again after a container event (or once a minute as a
	// safety net) instead of on every poll.
	watching atomic.Bool
	dirty    atomic.Bool
}

// relist is how long a list is trusted while events are being watched.
const relist = time.Minute

type getOnly struct{ next http.RoundTripper }

func (g getOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet {
		return nil, errors.New("docker client is read-only: refusing " + r.Method)
	}
	return g.next.RoundTrip(r)
}

// New returns a client for the socket at path.
func New(path string) *Client {
	t := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", path)
	}}
	c := &Client{
		http:   &http.Client{Transport: getOnly{t}, Timeout: 10 * time.Second},
		stream: &http.Client{Transport: getOnly{t}},
		cache:  map[string]Container{},
	}
	c.dirty.Store(true)
	return c
}

func (c *Client) get(ctx context.Context, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("docker GET %s: %s", path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(v)
}

// Containers lists all containers. Each one is inspected once; its GPU settings
// are fixed at creation, so later calls only need the ID list and run state.
// If the daemon cannot be listed, the last known containers are returned along
// with the error.
func (c *Client) Containers(ctx context.Context) ([]Container, error) {
	if c.watching.Load() && !c.dirty.Load() {
		c.mu.Lock()
		fresh := time.Since(c.listed) < relist
		out := slices.Clone(c.last)
		c.mu.Unlock()
		if fresh {
			return out, nil
		}
	}
	c.dirty.Store(false) // an event from now on asks for another list
	var list []struct {
		ID    string `json:"Id"`
		State string
	}
	if err := c.get(ctx, "/containers/json?all=1", &list); err != nil {
		c.dirty.Store(true)
		c.mu.Lock()
		defer c.mu.Unlock()
		return slices.Collect(maps.Values(c.cache)), err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	next := make(map[string]Container, len(list))
	out := make([]Container, 0, len(list))
	for _, item := range list {
		ct, ok := c.cache[item.ID]
		if !ok {
			var err error
			if ct, err = c.inspect(ctx, item.ID); err != nil {
				continue // removed between list and inspect
			}
		}
		if item.State != "" {
			ct.Running = item.State == "running"
		}
		next[item.ID] = ct
		out = append(out, ct)
	}
	c.cache = next
	c.last = slices.Clone(out)
	c.listed = time.Now()
	return out, nil
}

// Watch follows Docker's container events until ctx ends, reconnecting with a
// growing delay. Any create, start, stop, die, destroy, rename or update makes
// the next Containers call list again.
func (c *Client) Watch(ctx context.Context) {
	delay := time.Second
	for ctx.Err() == nil {
		err := c.follow(ctx)
		c.watching.Store(false)
		c.dirty.Store(true)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			delay = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(delay*2, time.Minute)
	}
}

func (c *Client) follow(ctx context.Context) error {
	q := url.Values{"filters": {`{"type":["container"]}`}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/events?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	res, err := c.stream.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("docker events: %s", res.Status)
	}
	c.dirty.Store(true) // anything may have changed while we were not watching
	c.watching.Store(true)
	dec := json.NewDecoder(res.Body)
	for {
		var ev struct{ Action string }
		if err := dec.Decode(&ev); err != nil {
			return err
		}
		switch strings.SplitN(ev.Action, ":", 2)[0] { // "exec_start: sh" and the like carry a suffix
		case "create", "start", "stop", "die", "kill", "destroy", "rename", "update", "pause", "unpause", "restart":
			c.dirty.Store(true)
			if ev.Action == "rename" || ev.Action == "update" {
				c.forget()
			}
		}
	}
}

// forget drops cached inspections, so names and settings are read again.
func (c *Client) forget() {
	c.mu.Lock()
	c.cache = map[string]Container{}
	c.mu.Unlock()
}

func (c *Client) inspect(ctx context.Context, id string) (Container, error) {
	var in struct {
		ID     string `json:"Id"`
		Name   string
		Config struct {
			Image  string
			Env    []string
			Labels map[string]string
		}
		State      struct{ Running bool }
		HostConfig struct {
			Runtime        string
			NetworkMode    string
			PortBindings   map[string][]struct{ HostPort string }
			DeviceRequests []assign.DeviceRequest
		}
		NetworkSettings struct {
			Networks map[string]struct {
				IPAddress  string
				IPAMConfig *struct{ IPv4Address string }
			}
		}
	}
	if err := c.get(ctx, "/containers/"+id+"/json", &in); err != nil {
		return Container{}, err
	}
	ct := Container{
		ID:             in.ID,
		Name:           strings.TrimPrefix(in.Name, "/"),
		Image:          in.Config.Image,
		Icon:           in.Config.Labels[iconLabel],
		Managed:        in.Config.Labels[managedLabel],
		Self:           in.Config.Labels[selfLabel] != "",
		Running:        in.State.Running,
		Runtime:        in.HostConfig.Runtime,
		DeviceRequests: in.HostConfig.DeviceRequests,
	}
	if w := in.Config.Labels[webuiLabel]; w != "" {
		ip := ""
		if n, ok := in.NetworkSettings.Networks[in.HostConfig.NetworkMode]; ok {
			ip = n.IPAddress
			if n.IPAMConfig != nil && n.IPAMConfig.IPv4Address != "" {
				ip = n.IPAMConfig.IPv4Address
			}
		}
		ports := map[string]string{}
		for k, v := range in.HostConfig.PortBindings {
			if len(v) > 0 && v[0].HostPort != "" {
				ports[strings.TrimSuffix(k, "/tcp")] = v[0].HostPort
			}
		}
		ct.WebUI = WebUI(w, in.HostConfig.NetworkMode, ip, ports)
	}
	for _, e := range in.Config.Env {
		if strings.HasPrefix(e, "NVIDIA_") {
			ct.Env = append(ct.Env, e)
		}
	}
	return ct, nil
}

var portRe = regexp.MustCompile(`\[PORT:(\d+)\]`)

// WebUI fills in an Unraid web UI label the way Unraid's Docker tab does.
// On the default bridge (and host networking) [IP] means the server's own
// address, which only the viewer's browser knows, so it is left in place; on
// a custom network with its own address (br0 and the like) it is that address
// and ports are not mapped.
func WebUI(label, network, ip string, ports map[string]string) string {
	own := ip != "" && network != "" && network != "bridge" && network != "host" && network != "default"
	if own {
		label = strings.ReplaceAll(label, "[IP]", ip)
	}
	return portRe.ReplaceAllStringFunc(label, func(m string) string {
		p := portRe.FindStringSubmatch(m)[1]
		if hp, ok := ports[p]; ok && !own {
			return hp
		}
		return p
	})
}

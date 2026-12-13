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
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TRusselo/nvbars/internal/assign"
)

const (
	iconLabel = "net.unraid.docker.icon"
	selfLabel = "io.github.trusselo.nvbars" // set by our Dockerfile
)

// Container holds only what GPU attribution needs. Other env vars (which often
// carry secrets) are dropped as soon as they are read.
type Container struct {
	ID             string
	Name           string
	Image          string
	Icon           string
	Self           bool // this is an nvbars container
	Running        bool
	Runtime        string
	Env            []string // NVIDIA_* only
	DeviceRequests []assign.DeviceRequest
}

// Client talks to the Docker daemon over its unix socket.
type Client struct {
	http  *http.Client
	mu    sync.Mutex
	cache map[string]Container
}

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
	return &Client{
		http:  &http.Client{Transport: getOnly{t}, Timeout: 10 * time.Second},
		cache: map[string]Container{},
	}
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
	var list []struct {
		ID    string `json:"Id"`
		State string
	}
	if err := c.get(ctx, "/containers/json?all=1", &list); err != nil {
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
	return out, nil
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
			DeviceRequests []assign.DeviceRequest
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
		Self:           in.Config.Labels[selfLabel] != "",
		Running:        in.State.Running,
		Runtime:        in.HostConfig.Runtime,
		DeviceRequests: in.HostConfig.DeviceRequests,
	}
	for _, e := range in.Config.Env {
		if strings.HasPrefix(e, "NVIDIA_") {
			ct.Env = append(ct.Env, e)
		}
	}
	return ct, nil
}

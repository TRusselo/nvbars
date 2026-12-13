// Package ollama is a small client for the Ollama API.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Model is a loaded or downloaded model. SizeVRAM and ExpiresAt are only set
// for loaded ones.
type Model struct {
	Name          string    `json:"name"`
	Size          uint64    `json:"size"`
	SizeVRAM      uint64    `json:"size_vram"`
	ExpiresAt     time.Time `json:"expires_at"`
	Digest        string    `json:"digest,omitempty"`
	ContextLength int       `json:"context_length,omitempty"` // loaded models, newer Ollama only
	ModifiedAt    time.Time `json:"modified_at,omitzero"`     // downloaded models
	Details       Details   `json:"details"`
}

// Details describes how a model was built.
type Details struct {
	Family            string `json:"family,omitempty"`
	ParameterSize     string `json:"parameter_size,omitempty"`
	QuantizationLevel string `json:"quantization_level,omitempty"`
}

// Progress is one line of a streaming pull.
type Progress struct {
	Status    string `json:"status"`
	Total     uint64 `json:"total"`
	Completed uint64 `json:"completed"`
	Error     string `json:"error"`
}

// Percent is the download progress of the current layer, 0-100.
func (p Progress) Percent() int {
	if p.Total == 0 {
		return 0
	}
	return int(p.Completed * 100 / p.Total)
}

// Client talks to one Ollama instance.
type Client struct{ base string }

// New returns a client for the instance at base, e.g. http://host:11434.
func New(base string) *Client { return &Client{strings.TrimRight(base, "/")} }

func (c *Client) do(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		defer res.Body.Close()
		var e struct{ Error string }
		json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&e)
		return nil, fmt.Errorf("ollama %s: %s %s", path, res.Status, e.Error)
	}
	return res, nil
}

func (c *Client) models(ctx context.Context, path string) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct{ Models []Model }
	return out.Models, json.NewDecoder(res.Body).Decode(&out)
}

// Loaded lists the models in memory.
func (c *Client) Loaded(ctx context.Context) ([]Model, error) { return c.models(ctx, "/api/ps") }

// Downloaded lists the models on disk.
func (c *Client) Downloaded(ctx context.Context) ([]Model, error) {
	return c.models(ctx, "/api/tags")
}

// Load warms a model into memory.
func (c *Client) Load(ctx context.Context, model string) error {
	return c.generate(ctx, map[string]any{"model": model})
}

// LoadKeeping warms a model into memory with an explicit keep-alive (for
// example -1 to keep it loaded for good).
func (c *Client) LoadKeeping(ctx context.Context, model string, keepAlive any) error {
	return c.generate(ctx, map[string]any{"model": model, "keep_alive": keepAlive})
}

// Unload frees a model's memory now.
func (c *Client) Unload(ctx context.Context, model string) error {
	return c.generate(ctx, map[string]any{"model": model, "keep_alive": 0})
}

// generate sends a prompt-less request, which only loads or unloads. Embedding
// models reject /api/generate, so those go through /api/embed.
func (c *Client) generate(ctx context.Context, body map[string]any) error {
	res, err := c.do(ctx, http.MethodPost, "/api/generate", body)
	if err != nil && strings.Contains(err.Error(), "does not support generate") {
		body["input"] = ""
		res, err = c.do(ctx, http.MethodPost, "/api/embed", body)
	}
	if err != nil {
		return err
	}
	io.Copy(io.Discard, res.Body)
	return res.Body.Close()
}

// Pull downloads a model, reporting progress until done.
func (c *Client) Pull(ctx context.Context, model string, report func(Progress)) error {
	res, err := c.do(ctx, http.MethodPost, "/api/pull", map[string]any{"model": model, "stream": true})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	dec := json.NewDecoder(res.Body)
	last := ""
	for {
		var p Progress
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}
		if p.Error != "" {
			return errors.New("ollama pull: " + p.Error)
		}
		last = p.Status
		report(p)
	}
	if last != "success" {
		return fmt.Errorf("ollama pull: stream ended at %q", last)
	}
	return nil
}

// Package unraid reads the two Unraid files that let nvbars link a container
// to its template editor and show whether its image has an update. Both are
// optional read-only mounts; without them nvbars works as before.
package unraid

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// TemplatesDir is where Unraid keeps the templates of installed containers.
// Links to the editor must name the file as it is on the server.
const TemplatesDir = "/boot/config/plugins/dockerMan/templates-user"

// Info looks up templates and update checks. The zero value finds nothing.
type Info struct {
	Templates    string // mounted copy of TemplatesDir, may be ""
	UpdateStatus string // mounted unraid-update-status.json, may be ""

	mu        sync.Mutex
	checked   time.Time
	byName    map[string]string // container name -> template file name
	statusMod time.Time
	status    map[string]bool // normalised image -> up to date
}

// Template returns the server path of name's template for a container that
// Unraid manages, or "" if it has none. With the templates folder mounted
// the file is found by its <Name>, as Unraid does; without it the file name
// Unraid uses for new templates is assumed.
func (i *Info) Template(name, managed string) string {
	if managed != "dockerman" {
		return ""
	}
	if i == nil || i.Templates == "" {
		return TemplatesDir + "/my-" + strings.NewReplacer("/", "", `\`, "").Replace(name) + ".xml"
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.byName == nil || time.Since(i.checked) > time.Minute {
		i.byName = readTemplates(i.Templates)
		i.checked = time.Now()
	}
	if f, ok := i.byName[name]; ok {
		return TemplatesDir + "/" + f
	}
	return ""
}

func readTemplates(dir string) map[string]string {
	out := map[string]string{}
	files, _ := filepath.Glob(filepath.Join(dir, "*.xml"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil || len(b) > 1<<20 {
			continue
		}
		var t struct {
			Name string `xml:"Name"`
		}
		if xml.Unmarshal(b, &t) == nil && t.Name != "" {
			out[strings.TrimSpace(t.Name)] = filepath.Base(f)
		}
	}
	return out
}

// Update reports Unraid's last update check for image: "available",
// "current", or "" if unknown.
func (i *Info) Update(image string) string {
	if i == nil || i.UpdateStatus == "" || image == "" || strings.Contains(image, "@sha256:") {
		return "" // a pinned image is never "out of date"
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if fi, err := os.Stat(i.UpdateStatus); err == nil && !fi.ModTime().Equal(i.statusMod) {
		i.status = readStatus(i.UpdateStatus)
		i.statusMod = fi.ModTime()
	}
	up, ok := i.status[Normalise(image)]
	switch {
	case !ok:
		return ""
	case up:
		return "current"
	default:
		return "available"
	}
}

func readStatus(path string) map[string]bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var raw map[string]struct {
		Status any `json:"status"`
	}
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	out := make(map[string]bool, len(raw))
	for img, v := range raw {
		switch s := v.Status.(type) {
		case string:
			if s == "true" || s == "false" {
				out[Normalise(img)] = s == "true"
			}
		case bool:
			out[Normalise(img)] = s
		}
	}
	return out
}

// Normalise writes an image reference the way Unraid keys its update checks:
// no docker.io/ prefix, library/ for official images, and a tag.
func Normalise(image string) string {
	image = strings.TrimPrefix(image, "docker.io/")
	image = strings.TrimPrefix(image, "index.docker.io/")
	if !strings.Contains(image, "/") {
		image = "library/" + image
	}
	if !strings.Contains(image[strings.LastIndex(image, "/")+1:], ":") {
		image += ":latest"
	}
	return image
}

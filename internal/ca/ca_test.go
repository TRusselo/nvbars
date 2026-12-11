// Package ca checks that the repository meets Unraid Community Apps'
// submission rules (https://ca.unraid.net/submit/help).
package ca

import (
	"encoding/xml"
	"os"
	"strings"
	"testing"
)

const raw = "https://raw.githubusercontent.com/TRusselo/nvbars/main/"

func read(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile("../../" + path)
	if err != nil {
		t.Fatal(err)
	}
	if v == nil {
		return
	}
	if err := xml.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// A link into this repository must point at a file that exists.
func checkLink(t *testing.T, url string) {
	t.Helper()
	if path, ok := strings.CutPrefix(url, raw); ok {
		if _, err := os.Stat("../../" + path); err != nil {
			t.Errorf("%s points at a missing file", url)
		}
	}
}

func TestLicense(t *testing.T) { read(t, "LICENSE", nil) }

func TestProfile(t *testing.T) {
	var p struct {
		XMLName                xml.Name `xml:"CommunityApplications"`
		Profile, Icon, WebPage string
	}
	read(t, "ca_profile.xml", &p)
	if strings.TrimSpace(p.Profile) == "" || p.Icon == "" || p.WebPage == "" {
		t.Errorf("Profile is required; Icon and WebPage are recommended: %+v", p)
	}
	checkLink(t, p.Icon)
}

func TestTemplate(t *testing.T) {
	var c struct {
		XMLName                                            xml.Name `xml:"Container"`
		Name, Repository, Registry, Overview, Category     string
		Support, Project, TemplateURL, Icon, ReadMe, WebUI string
		License, Privileged                                string
		Screenshot                                         []string
	}
	read(t, "templates/nvbars.xml", &c)
	for field, v := range map[string]string{
		"Name": c.Name, "Repository": c.Repository, "Registry": c.Registry, "Overview": c.Overview,
		"Category": c.Category, "Support": c.Support, "Project": c.Project, "Icon": c.Icon,
		"WebUI": c.WebUI, "License": c.License,
	} {
		if strings.TrimSpace(v) == "" {
			t.Errorf("<%s> is empty", field)
		}
	}
	// Users install from a registry, so a locally built tag will not do.
	if !strings.HasPrefix(c.Repository, "ghcr.io/trusselo/nvbars") {
		t.Errorf("<Repository> %q is not the published image", c.Repository)
	}
	if c.TemplateURL != raw+"templates/nvbars.xml" {
		t.Errorf("<TemplateURL> must be the raw URL of this file, got %q", c.TemplateURL)
	}
	if c.Privileged != "false" {
		t.Errorf("<Privileged> = %q", c.Privileged)
	}
	for _, url := range append(c.Screenshot, c.Icon, c.ReadMe) {
		checkLink(t, url)
	}
}

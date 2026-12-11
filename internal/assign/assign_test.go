package assign

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

const (
	uuid0 = "GPU-11111111-1111-1111-1111-111111111111" // index 0
	uuid1 = "GPU-22222222-2222-2222-2222-222222222222" // index 1
)

var gpus = []GPU{{Index: 0, UUID: uuid0}, {Index: 1, UUID: uuid1}}

func both(via string) []Grant { return []Grant{{uuid0, via}, {uuid1, via}} }

func TestGrants(t *testing.T) {
	env := func(v string) []string { return []string{"NVIDIA_VISIBLE_DEVICES=" + v} }
	cases := []struct {
		name string
		spec Spec
		want []Grant
	}{
		{"all", Spec{Runtime: "nvidia", Env: env("all")}, both("all")},
		{"uuid", Spec{Runtime: "nvidia", Env: env(uuid1)}, []Grant{{uuid1, "UUID"}}},
		{"index", Spec{Runtime: "nvidia", Env: env("0")}, []Grant{{uuid0, "index 0"}}},
		{"list", Spec{Runtime: "nvidia", Env: env("0," + uuid1)}, []Grant{{uuid0, "index 0"}, {uuid1, "UUID"}}},
		{"unknown uuid", Spec{Runtime: "nvidia", Env: env("GPU-dead")}, nil},
		{"none", Spec{Runtime: "nvidia", Env: env("none")}, nil},
		{"void", Spec{Runtime: "nvidia", Env: env("void")}, nil},
		{"empty", Spec{Runtime: "nvidia", Env: env("")}, nil},
		{"unset", Spec{Runtime: "nvidia"}, nil},
		{"env ignored by runc", Spec{Runtime: "runc", Env: env("all")}, nil},
		{"gpus all", Spec{Runtime: "runc", DeviceRequests: []DeviceRequest{{Count: -1, Capabilities: [][]string{{"gpu"}}}}}, both("all")},
		{"gpus count", Spec{DeviceRequests: []DeviceRequest{{Count: 1, Capabilities: [][]string{{"gpu"}}}}}, []Grant{{uuid0, "count 1"}}},
		{"gpus device overrides env", Spec{Runtime: "nvidia", Env: env("all"), DeviceRequests: []DeviceRequest{{DeviceIDs: []string{uuid1}, Capabilities: [][]string{{"gpu"}}}}}, []Grant{{uuid1, "UUID"}}},
		{"cdi", Spec{DeviceRequests: []DeviceRequest{{Driver: "cdi", DeviceIDs: []string{"nvidia.com/gpu=1"}}}}, []Grant{{uuid1, "index 1"}}},
		{"non-gpu request", Spec{DeviceRequests: []DeviceRequest{{Count: -1, Capabilities: [][]string{{"tpu"}}}}}, nil},
	}
	for _, c := range cases {
		if got := Grants(c.spec, gpus); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Real container settings captured from an Unraid host (anonymised).
func TestUnraidFixture(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/unraid/containers.json")
	if err != nil {
		t.Fatal(err)
	}
	var cs []struct {
		Name       string
		Config     struct{ Env []string }
		HostConfig struct {
			Runtime        string
			DeviceRequests []DeviceRequest
		}
	}
	if err := json.Unmarshal(raw, &cs); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range cs {
		var parts []string
		for _, g := range Grants(Spec{Runtime: c.HostConfig.Runtime, Env: c.Config.Env, DeviceRequests: c.HostConfig.DeviceRequests}, gpus) {
			parts = append(parts, g.UUID[4:5]+":"+g.Via)
		}
		got[strings.TrimPrefix(c.Name, "/")] = strings.Join(parts, " ")
	}
	want := map[string]string{
		"tdarr-node-1660":    "1:UUID",
		"tdarr":              "1:all 2:all",
		"rustdesk":           "",
		"gpus-flag-app":      "1:all 2:all",
		"faster-whisper-gpu": "1:UUID",
		"frigate":            "2:UUID",
		"custom-app":         "2:UUID",
		"immich":             "1:all 2:all",
		"Dispatcharr":        "1:all 2:all",
		"EmbyServer":         "1:all 2:all",
		"ollama":             "2:UUID",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

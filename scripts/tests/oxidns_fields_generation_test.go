// Run from the project root on the test host with OxiDNS 1.7.1 on PATH:
//
//	bash scripts/tests/oxidns_fields_generation.sh [browser-settings.json]
//
// The overlay shares the actual HTTP test harness and keeps core-dependent
// checks out of the backend's regular Go test suite.
package oxidns_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"configflow/internal/api/generate"
	api "configflow/internal/api/oxidns"
	"configflow/internal/httpx/httpxtest"
	"configflow/internal/server"
	"configflow/internal/yamlx"
)

// TestOxiDNSFieldsGeneration checks direct edits from the saved draft through
// preview and download with an isolated repository and the official core.
func TestOxiDNSFieldsGeneration(t *testing.T) {
	var fixture struct {
		Before map[string]any
		Edits  map[string]json.RawMessage
	}
	readJSON := func(path string, out any) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatal(err)
		}
	}
	readJSON("../../../../scripts/tests/oxidns_fields_generation.json", &fixture)
	source, ok := fixture.Before["native_config"].(string)
	if !ok || len(fixture.Edits) == 0 {
		t.Fatal("missing fixture config or edits")
	}
	want, err := yamlx.Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	// Apply only the specified leaf changes. Comparing complete trees also
	// catches lost siblings, type changes, and accidentally reordered instances.
	for path, value := range fixture.Edits {
		n := want
		for part := range strings.SplitSeq(path, ".") {
			if i, err := strconv.Atoi(part); err == nil {
				if i < 0 || i >= len(n.Content) {
					t.Fatalf("unknown fixture index in %q", path)
				}
				n = n.Content[i]
			} else {
				n = yamlx.Get(n, part)
			}
			if n == nil {
				t.Fatalf("unknown fixture path %q", path)
			}
		}
		replacement, err := yamlx.FromJSON(value)
		if err != nil {
			t.Fatal(err)
		}
		*n = *replacement
	}
	expected, err := yamlx.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	check := func(stage, text string) {
		t.Helper()
		got, err := yamlx.Parse([]byte(text))
		if err != nil || !yamlx.Equal(got, want) {
			t.Fatalf("%s: %v\nwant:\n%s\ngot:\n%s", stage, err, expected, text)
		}
	}
	text := string(expected)
	var browser struct {
		Before, After map[string]any
	}
	if input := os.Getenv("BROWSER_SETTINGS"); input != "" {
		readJSON(input, &browser)
		if !reflect.DeepEqual(browser.Before, fixture.Before) || browser.After["config_mode"] != "native" ||
			!reflect.DeepEqual(browser.After["additional_files"], fixture.Before["additional_files"]) {
			t.Fatal("unexpected browser input or changed attachments")
		}
		text, _ = browser.After["native_config"].(string)
		check("browser", text)
		t.Log("verified browser output")
	}

	s := httpxtest.New(t, httpxtest.Options{RepoOptions: server.RepoOptions()})
	api.New(api.Deps{Repo: s.Repo}).Register(s.App.Router)
	generate.New(generate.Deps{Repo: s.Repo}).Register(s.App.Router)
	const profile = "/api/profiles/default/"
	const settings = profile + "oxidns/settings"
	const download = profile + "generate/oxidns"
	post := func(path string, body any) *httpxtest.Object {
		t.Helper()
		return s.Post(profile+"oxidns/"+path, httpxtest.JSON(body)).WantStatus(200).Object()
	}
	post("settings", fixture.Before)
	before := s.Get(settings).WantStatus(200)
	initial := post("editor", map[string]any{"settings": before.Object()}).GetObject("settings")
	applied := post("native-settings/apply", map[string]any{"settings": initial, "native_config": text}).GetObject("settings")
	check("native apply", applied.GetString("native_config"))
	// If captured, replay the complete browser POST body to exercise the exact
	// settings that were saved, including fields outside the native document.
	var payload any = applied
	if browser.After != nil {
		payload = browser.After
	}
	draft := map[string]any{"settings": payload}
	validation := post("validate", draft)
	if !validation.GetBool("valid") || validation.GetString("schema_version") != "1.7.1" {
		t.Fatalf("validation failed: %v", validation.Value("issues"))
	}
	check("render", post("render", draft).GetString("config"))
	s.Post(settings, httpxtest.JSON(payload), httpxtest.Header("If-Match", before.Header.Get("ETag"))).WantStatus(200)
	saved := s.Get(settings).WantStatus(200).Object()
	check("save and reload", saved.GetString("native_config"))
	preview := s.Post(download+"/preview", httpxtest.JSON(map[string]any{})).WantStatus(200)
	check("preview", preview.Object().GetString("content"))
	pkg := s.Post(download, httpxtest.JSON(map[string]any{})).WantStatus(200)
	z, err := zip.NewReader(bytes.NewReader(pkg.Body), int64(len(pkg.Body)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"config.yaml":            "",
		"rules/custom_hosts.txt": "192.0.2.88 local.example.test\n",
		"extra/bytes.bin":        "\x00\x01\xfe\xff",
	}
	if len(z.File) != len(files) {
		t.Fatalf("ZIP has %d entries, want %d", len(z.File), len(files))
	}
	dir := t.TempDir()
	for name, content := range files {
		data, err := fs.ReadFile(z, name)
		if err != nil {
			t.Fatal(err)
		}
		if name == "config.yaml" {
			check("ZIP", string(data))
		} else if string(data) != content {
			t.Fatalf("ZIP bytes changed: %s", name)
		}
		target := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "oxidns", "check", "--graph", "-c", "config.yaml")
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("oxidns check: %v\n%s", err, output)
	}
	t.Logf("checked generated ZIP\n%s", output)
}

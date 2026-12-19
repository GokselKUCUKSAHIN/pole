//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type flags struct {
	NewCheckout bool   `json:"newCheckout"`
	MaxItems    int    `json:"maxItems"`
	Label       string `json:"label"`
}

type hookEvent struct {
	Field string `json:"field"`
	Old   any    `json:"old"`
	New   any    `json:"new"`
}

const (
	jsonURL        = "http://127.0.0.1:18081"
	jsonReplicaURL = "http://127.0.0.1:18082"
	yamlURL        = "http://127.0.0.1:18083"
	tomlURL        = "http://127.0.0.1:18084"
)

func TestMain(m *testing.M) {
	if err := waitForAllHealthy(20 * time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "compose services are not healthy: %v\n", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestInitialLoadByFormat(t *testing.T) {
	resetData(t)

	assertFlags(t, jsonURL, flags{NewCheckout: false, MaxItems: 10, Label: "json-initial"})
	assertFlags(t, jsonReplicaURL, flags{NewCheckout: false, MaxItems: 10, Label: "json-initial"})
	assertFlags(t, yamlURL, flags{NewCheckout: false, MaxItems: 20, Label: "yaml-initial"})
	assertFlags(t, tomlURL, flags{NewCheckout: false, MaxItems: 30, Label: "toml-initial"})
}

func TestJSONReloadAndHooks(t *testing.T) {
	resetData(t)
	waitFlags(t, jsonURL, flags{NewCheckout: false, MaxItems: 10, Label: "json-initial"})

	writeFile(t, "flags.json", `{
  "newCheckout": true,
  "maxItems": 15,
  "label": "json-updated"
}
`)

	want := flags{NewCheckout: true, MaxItems: 15, Label: "json-updated"}
	waitFlags(t, jsonURL, want)
	waitHook(t, jsonURL, "newCheckout")
	waitHook(t, jsonURL, "maxItems")
	waitHook(t, jsonURL, "label")
}

func TestJSONReplicaSeesSameReload(t *testing.T) {
	resetData(t)
	waitFlags(t, jsonURL, flags{NewCheckout: false, MaxItems: 10, Label: "json-initial"})
	waitFlags(t, jsonReplicaURL, flags{NewCheckout: false, MaxItems: 10, Label: "json-initial"})

	writeFile(t, "flags.json", `{
  "newCheckout": true,
  "maxItems": 11,
  "label": "shared-update"
}
`)

	want := flags{NewCheckout: true, MaxItems: 11, Label: "shared-update"}
	waitFlags(t, jsonURL, want)
	waitFlags(t, jsonReplicaURL, want)
}

func TestYAMLReload(t *testing.T) {
	resetData(t)
	waitFlags(t, yamlURL, flags{NewCheckout: false, MaxItems: 20, Label: "yaml-initial"})

	writeFile(t, "flags.yaml", `newCheckout: true
maxItems: 25
label: yaml-updated
`)

	waitFlags(t, yamlURL, flags{NewCheckout: true, MaxItems: 25, Label: "yaml-updated"})
}

func TestTOMLReload(t *testing.T) {
	resetData(t)
	waitFlags(t, tomlURL, flags{NewCheckout: false, MaxItems: 30, Label: "toml-initial"})

	writeFile(t, "flags.toml", `newCheckout = true
maxItems = 35
label = "toml-updated"
`)

	waitFlags(t, tomlURL, flags{NewCheckout: true, MaxItems: 35, Label: "toml-updated"})
}

func TestInvalidReloadKeepsLastValidValues(t *testing.T) {
	resetData(t)
	initial := flags{NewCheckout: false, MaxItems: 10, Label: "json-initial"}
	waitFlags(t, jsonURL, initial)

	writeFile(t, "flags.json", `{`)
	time.Sleep(600 * time.Millisecond)
	assertFlags(t, jsonURL, initial)

	writeFile(t, "flags.json", `{
  "newCheckout": true,
  "maxItems": 12,
  "label": "json-recovered"
}
`)
	waitFlags(t, jsonURL, flags{NewCheckout: true, MaxItems: 12, Label: "json-recovered"})
}

func TestUnknownKeyReloadKeepsLastValidValues(t *testing.T) {
	resetData(t)
	initial := flags{NewCheckout: false, MaxItems: 10, Label: "json-initial"}
	waitFlags(t, jsonURL, initial)

	writeFile(t, "flags.json", `{
  "newCheckout": true,
  "maxItems": 99,
  "label": "should-not-apply",
  "extra": true
}
`)
	time.Sleep(600 * time.Millisecond)
	assertFlags(t, jsonURL, initial)
}

func resetData(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatalf("read testdata: %v", err)
	}
	if err := os.MkdirAll("data", 0755); err != nil {
		t.Fatalf("mkdir data: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		src := filepath.Join("testdata", entry.Name())
		dst := filepath.Join("data", entry.Name())
		body, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("read %s: %v", src, err)
		}
		if err := os.WriteFile(dst, body, 0644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
	}

	waitFlags(t, jsonURL, flags{NewCheckout: false, MaxItems: 10, Label: "json-initial"})
	waitFlags(t, jsonReplicaURL, flags{NewCheckout: false, MaxItems: 10, Label: "json-initial"})
	waitFlags(t, yamlURL, flags{NewCheckout: false, MaxItems: 20, Label: "yaml-initial"})
	waitFlags(t, tomlURL, flags{NewCheckout: false, MaxItems: 30, Label: "toml-initial"})
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	path := filepath.Join("data", name)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func waitForAllHealthy(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	urls := []string{jsonURL, jsonReplicaURL, yamlURL, tomlURL}
	for _, base := range urls {
		for {
			if time.Now().After(deadline) {
				return fmt.Errorf("timeout waiting for %s/health", base)
			}
			resp, err := http.Get(base + "/health")
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					break
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	return nil
}

func waitFlags(t *testing.T, base string, want flags) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last flags
	var lastErr error
	for time.Now().Before(deadline) {
		got, err := fetchFlags(base)
		if err == nil && got == want {
			return
		}
		last, lastErr = got, err
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s flags: got %+v err=%v, want %+v", base, last, lastErr, want)
}

func assertFlags(t *testing.T, base string, want flags) {
	t.Helper()
	got, err := fetchFlags(base)
	if err != nil {
		t.Fatalf("%s fetch: %v", base, err)
	}
	if got != want {
		t.Fatalf("%s flags: got %+v, want %+v", base, got, want)
	}
}

func waitHook(t *testing.T, base, field string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		events, err := fetchHooks(base)
		if err == nil {
			for _, event := range events {
				if event.Field == field {
					return
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s missing hook event for %s", base, field)
}

func fetchFlags(base string) (flags, error) {
	var out flags
	if err := getJSON(base+"/flags", &out); err != nil {
		return flags{}, err
	}
	return out, nil
}

func fetchHooks(base string) ([]hookEvent, error) {
	var out []hookEvent
	if err := getJSON(base+"/hooks", &out); err != nil {
		return nil, err
	}
	return out, nil
}

func getJSON(url string, dest any) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("status %d: %s", resp.StatusCode, body)
	}
	return json.NewDecoder(resp.Body).Decode(dest)
}

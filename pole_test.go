package pole

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

type testConfig struct {
	Name    string `json:"name" yaml:"name" toml:"name"`
	Value   int    `json:"value" yaml:"value" toml:"value"`
	Enabled bool   `json:"enabled" yaml:"enabled" toml:"enabled"`
}

type testConfigWithCallback struct {
	Value int `json:"value" onChange:"OnValueChanged"`
}

var (
	callbackOld   atomic.Int64
	callbackNew   atomic.Int64
	callbackCount atomic.Int32
)

func (c *testConfigWithCallback) OnValueChanged(old, new int) {
	callbackOld.Store(int64(old))
	callbackNew.Store(int64(new))
	callbackCount.Add(1)
}

func resetCallbackProbe() {
	callbackOld.Store(0)
	callbackNew.Store(0)
	callbackCount.Store(0)
}

type sliceConfig struct {
	Items []string `json:"items"`
}

type taggedYAMLConfig struct {
	NewCheckout bool `yaml:"newCheckout"`
	BetaMode    bool `yaml:"betaMode"`
}

type missingHookConfig struct {
	Value int `json:"value" onChange:"DoesNotExist"`
}

type badSigConfig struct {
	Value int `json:"value" onChange:"OnValueChanged"`
}

func (c *badSigConfig) OnValueChanged(s string) {}

type unexportedHookConfig struct {
	Value int `json:"value" onChange:"onValueChanged"`
}

func (c *unexportedHookConfig) onValueChanged() {}

func createTempJSON(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	return path
}

func shortInterval[T any]() func(*FileReader[T]) {
	return WithCheckInterval[T](10 * time.Millisecond)
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !cond() {
		t.Fatal("timed out waiting for condition")
	}
}

func TestRead_ReturnsFileReader(t *testing.T) {
	path := createTempJSON(t, `{"name":"test","value":42,"enabled":true}`)

	reader, err := Read[testConfig](path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()
	if reader == nil {
		t.Fatal("expected non-nil FileReader")
	}
}

func TestRead_NonExistentFile(t *testing.T) {
	_, err := Read[testConfig]("/nonexistent/path/config.json")
	if err == nil {
		t.Fatal("expected error for non-existent file")
	}
}

func TestRead_UnsupportedExtension(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.cfg")
	_ = os.WriteFile(path, []byte("key=value"), 0644)

	_, err := Read[testConfig](path)
	if err == nil {
		t.Fatal("expected error for unsupported file extension")
	}
}

func TestRead_PointerTypeRejected(t *testing.T) {
	path := createTempJSON(t, `{"name":"test","value":1,"enabled":true}`)
	_, err := Read[*testConfig](path)
	if err == nil {
		t.Fatal("expected error for pointer type T")
	}
}

func TestRead_NonPositiveIntervalRejected(t *testing.T) {
	path := createTempJSON(t, `{"name":"test","value":1,"enabled":true}`)

	if _, err := Read[testConfig](path, WithCheckInterval[testConfig](0)); err == nil {
		t.Fatal("expected error for zero interval")
	}
	if _, err := Read[testConfig](path, WithCheckInterval[testConfig](-time.Second)); err == nil {
		t.Fatal("expected error for negative interval")
	}
}

func TestRead_UnknownJSONField(t *testing.T) {
	path := createTempJSON(t, `{"name":"test","value":1,"enabled":true,"extra":true}`)
	_, err := Read[testConfig](path)
	if err == nil {
		t.Fatal("expected error for unknown JSON field")
	}
}

func TestRead_UnknownYAMLField(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	_ = os.WriteFile(path, []byte("name: yaml\nvalue: 7\nenabled: true\nextra: true\n"), 0644)

	_, err := Read[testConfig](path)
	if err == nil {
		t.Fatal("expected error for unknown YAML field")
	}
}

func TestRead_UnknownTOMLField(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	_ = os.WriteFile(path, []byte("name = \"toml\"\nvalue = 5\nenabled = false\nextra = true\n"), 0644)

	_, err := Read[testConfig](path)
	if err == nil {
		t.Fatal("expected error for unknown TOML field")
	}
}

func TestRead_UnknownFieldsAllowed(t *testing.T) {
	path := createTempJSON(t, `{"name":"test","value":1,"enabled":true,"extra":true}`)
	reader, err := Read[testConfig](path, WithUnknownFields[testConfig]())
	if err != nil {
		t.Fatalf("expected unknown JSON field to be ignored: %v", err)
	}
	defer reader.Close()
	if reader.Current().Name != "test" {
		t.Errorf("unexpected values: %+v", reader.Current())
	}
}

func TestReload_ErrorHandlerReplacesStdout(t *testing.T) {
	path := createTempJSON(t, `{"name":"test","value":1,"enabled":true}`)
	var calls atomic.Int32
	reader, err := Read[testConfig](path,
		WithCheckInterval[testConfig](50*time.Millisecond),
		WithErrorHandler[testConfig](func(gotPath string, err error) {
			if gotPath != path {
				t.Errorf("handler path = %q, want %q", gotPath, path)
			}
			if err == nil {
				t.Error("expected reload error")
			}
			calls.Add(1)
		}),
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	if err := os.WriteFile(path, []byte(`{"name":`), 0644); err != nil {
		t.Fatalf("failed to write invalid config: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if calls.Load() > 0 {
			if reader.Current().Name != "test" {
				t.Errorf("failed reload changed current config: %+v", reader.Current())
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("expected error handler to be called after invalid reload")
}

func TestRead_YAMLWrongKeyIsError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "flags.yaml")
	_ = os.WriteFile(path, []byte("NewCheckout: true\nBetaMode: false\n"), 0644)

	_, err := Read[taggedYAMLConfig](path)
	if err == nil {
		t.Fatal("expected error for YAML keys that do not match tags")
	}
}

func TestRead_MissingOnChangeMethod(t *testing.T) {
	path := createTempJSON(t, `{"value":1}`)
	_, err := Read[missingHookConfig](path)
	if err == nil {
		t.Fatal("expected error for missing onChange method")
	}
}

func TestRead_BadOnChangeSignature(t *testing.T) {
	path := createTempJSON(t, `{"value":1}`)
	_, err := Read[badSigConfig](path)
	if err == nil {
		t.Fatal("expected error for invalid onChange signature")
	}
}

func TestRead_UnexportedOnChangeMethod(t *testing.T) {
	path := createTempJSON(t, `{"value":1}`)
	_, err := Read[unexportedHookConfig](path)
	if err == nil {
		t.Fatal("expected error for unexported onChange method")
	}
}

func TestCurrent_ReturnsInitialValues(t *testing.T) {
	path := createTempJSON(t, `{"name":"hello","value":99,"enabled":true}`)

	reader, err := Read[testConfig](path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	cfg := reader.Current()
	if cfg == nil {
		t.Fatal("Current() returned nil")
	}
	if cfg.Name != "hello" {
		t.Errorf("Name: got %q, want %q", cfg.Name, "hello")
	}
	if cfg.Value != 99 {
		t.Errorf("Value: got %d, want %d", cfg.Value, 99)
	}
	if !cfg.Enabled {
		t.Error("Enabled: got false, want true")
	}
}

func TestCurrent_ReturnsCopy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"items":["a"]}`), 0644); err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}

	reader, err := Read[sliceConfig](path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	cfg := reader.Current()
	cfg.Items[0] = "mutated"
	if reader.Current().Items[0] != "a" {
		t.Fatalf("mutating Current() copy changed stored config: %+v", reader.Current())
	}
}

// Core regression test: Current() must reflect file changes, not return stale first-read values.
func TestCurrent_UpdatesAfterFileChange(t *testing.T) {
	path := createTempJSON(t, `{"name":"initial","value":1,"enabled":false}`)

	reader, err := Read[testConfig](path, shortInterval[testConfig]())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	if reader.Current().Name != "initial" {
		t.Fatalf("pre-condition failed: expected 'initial', got %q", reader.Current().Name)
	}

	time.Sleep(20 * time.Millisecond)

	if err := os.WriteFile(path, []byte(`{"name":"updated","value":2,"enabled":true}`), 0644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	waitFor(t, 300*time.Millisecond, func() bool {
		return reader.Current().Name == "updated"
	})

	cfg := reader.Current()
	if cfg.Name != "updated" {
		t.Errorf("Name: got %q, want %q — Current() returned stale value", cfg.Name, "updated")
	}
	if cfg.Value != 2 {
		t.Errorf("Value: got %d, want 2", cfg.Value)
	}
	if !cfg.Enabled {
		t.Error("Enabled: got false, want true")
	}
}

func TestCurrent_ReloadsWhenMtimeUnchanged(t *testing.T) {
	path := createTempJSON(t, `{"name":"initial","value":1,"enabled":false}`)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}

	reader, err := Read[testConfig](path, shortInterval[testConfig]())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(path, []byte(`{"name":"updated","value":2,"enabled":true}`), 0644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	waitFor(t, 300*time.Millisecond, func() bool {
		return reader.Current().Name == "updated"
	})
}

func TestCurrent_RetriesAfterPartialWrite(t *testing.T) {
	path := createTempJSON(t, `{"name":"initial","value":1,"enabled":false}`)

	reader, err := Read[testConfig](path, shortInterval[testConfig]())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	time.Sleep(20 * time.Millisecond)

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := f.Write([]byte(`{"name":`)); err != nil {
		t.Fatalf("partial write: %v", err)
	}

	time.Sleep(40 * time.Millisecond)
	if reader.Current().Name != "initial" {
		t.Fatalf("partial write replaced config: %+v", reader.Current())
	}

	if _, err := f.Write([]byte(`"recovered","value":2,"enabled":true}`)); err != nil {
		t.Fatalf("complete write: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	waitFor(t, 400*time.Millisecond, func() bool {
		return reader.Current().Name == "recovered"
	})
}

func TestCurrent_MultipleChangesAllReflected(t *testing.T) {
	path := createTempJSON(t, `{"name":"v1","value":1,"enabled":false}`)

	reader, err := Read[testConfig](path, shortInterval[testConfig]())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	waitName := func(want string) {
		t.Helper()
		waitFor(t, 300*time.Millisecond, func() bool {
			return reader.Current().Name == want
		})
	}

	time.Sleep(20 * time.Millisecond)
	_ = os.WriteFile(path, []byte(`{"name":"v2","value":2,"enabled":true}`), 0644)
	waitName("v2")

	time.Sleep(20 * time.Millisecond)
	_ = os.WriteFile(path, []byte(`{"name":"v3","value":3,"enabled":false}`), 0644)
	waitName("v3")

	cfg := reader.Current()
	if cfg.Value != 3 {
		t.Errorf("Value: got %d, want 3", cfg.Value)
	}
}

func TestCurrent_OnChangeCallbackFired(t *testing.T) {
	resetCallbackProbe()
	path := createTempJSON(t, `{"value":10}`)

	reader, err := Read[testConfigWithCallback](path, shortInterval[testConfigWithCallback]())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	time.Sleep(20 * time.Millisecond)
	_ = os.WriteFile(path, []byte(`{"value":20}`), 0644)

	waitFor(t, 300*time.Millisecond, func() bool {
		return callbackCount.Load() > 0
	})

	if callbackCount.Load() == 0 {
		t.Error("onChange callback was not called")
	}
	if callbackOld.Load() != 10 {
		t.Errorf("callback old value: got %d, want 10", callbackOld.Load())
	}
	if callbackNew.Load() != 20 {
		t.Errorf("callback new value: got %d, want 20", callbackNew.Load())
	}
}

func TestCurrent_NoCallbackWhenValueUnchanged(t *testing.T) {
	resetCallbackProbe()
	path := createTempJSON(t, `{"value":10}`)

	reader, err := Read[testConfigWithCallback](path, shortInterval[testConfigWithCallback]())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	time.Sleep(20 * time.Millisecond)
	_ = os.WriteFile(path, []byte(`{"value":10}`), 0644)
	time.Sleep(100 * time.Millisecond)

	if callbackCount.Load() != 0 {
		t.Error("onChange should not fire when value is unchanged")
	}
}

func TestCurrent_ConcurrentReads(t *testing.T) {
	path := createTempJSON(t, `{"name":"start","value":0,"enabled":false}`)

	reader, err := Read[testConfig](path, shortInterval[testConfig]())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 50; i++ {
			_ = os.WriteFile(path, []byte(`{"name":"updated","value":1,"enabled":true}`), 0644)
			time.Sleep(5 * time.Millisecond)
		}
	}()

	for i := 0; i < 100; i++ {
		cfg := reader.Current()
		_ = cfg.Name
		time.Sleep(2 * time.Millisecond)
	}

	<-done
}

func TestClose_StopsReload(t *testing.T) {
	path := createTempJSON(t, `{"name":"initial","value":1,"enabled":false}`)

	reader, err := Read[testConfig](path, shortInterval[testConfig]())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	reader.Close()
	reader.Close()

	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(path, []byte(`{"name":"updated","value":2,"enabled":true}`), 0644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}
	time.Sleep(80 * time.Millisecond)

	if reader.Current().Name != "initial" {
		t.Fatalf("reload continued after Close: %+v", reader.Current())
	}
}

func TestRead_YAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	_ = os.WriteFile(path, []byte("name: yaml\nvalue: 7\nenabled: true\n"), 0644)

	reader, err := Read[testConfig](path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()
	cfg := reader.Current()
	if cfg.Name != "yaml" || cfg.Value != 7 {
		t.Errorf("unexpected values: %+v", cfg)
	}
}

func TestRead_TOML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	_ = os.WriteFile(path, []byte("name = \"toml\"\nvalue = 5\nenabled = false\n"), 0644)

	reader, err := Read[testConfig](path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()
	cfg := reader.Current()
	if cfg.Name != "toml" || cfg.Value != 5 {
		t.Errorf("unexpected values: %+v", cfg)
	}
}

func TestWithCheckInterval_UsedByWatcher(t *testing.T) {
	path := createTempJSON(t, `{"name":"before","value":1,"enabled":false}`)

	reader, err := Read[testConfig](path, WithCheckInterval[testConfig](500*time.Millisecond))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	// Watcher ticks are aligned to the wall clock. Wait until just after a
	// boundary so the next poll is about one full interval away.
	interval := 500 * time.Millisecond
	now := time.Now()
	next := now.Truncate(interval).Add(interval)
	time.Sleep(time.Until(next) + 20*time.Millisecond)

	_ = os.WriteFile(path, []byte(`{"name":"after","value":2,"enabled":true}`), 0644)
	time.Sleep(100 * time.Millisecond)

	if reader.Current().Name == "after" {
		t.Error("config updated too soon — check interval not respected")
	}
}

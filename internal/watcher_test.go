package internal

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewFileWatcher(t *testing.T) {
	called := false
	w := NewFileWatcher("/tmp/test.json", 5*time.Millisecond, func() bool {
		called = true
		return true
	})
	if w == nil {
		t.Fatal("Expected non-nil FileWatcher")
	}
	if w.path != "/tmp/test.json" {
		t.Errorf("Expected path '/tmp/test.json', got %q", w.path)
	}
	if w.onChange == nil {
		t.Error("Expected onChange to be set")
	}
	if w.done == nil {
		t.Error("Expected done channel to be initialized")
	}
	if called {
		t.Error("onChange should not be called on creation")
	}
}

func TestFileWatcher_Start_NilOnChange(t *testing.T) {
	w := NewFileWatcher("/tmp/test.json", 5*time.Millisecond, nil)
	err := w.Start()
	if err != nil {
		t.Errorf("Expected nil error for nil onChange, got %v", err)
	}
}

func TestFileWatcher_Start_NonPositiveInterval(t *testing.T) {
	w := NewFileWatcher("/tmp/test.json", 0, func() bool { return true })
	err := w.Start()
	if err == nil {
		t.Error("Expected error for non-positive interval")
	}
}

func TestFileWatcher_Start_NonExistentFile(t *testing.T) {
	w := NewFileWatcher("/tmp/non_existent_file_xyz_abc.json", 5*time.Millisecond, func() bool { return true })
	err := w.Start()
	if err == nil {
		t.Error("Expected error for non-existent file")
	}
}

func TestFileWatcher_Start_ValidFile(t *testing.T) {
	tmpFile := createTempFile(t, `{"test": true}`)
	w := NewFileWatcher(tmpFile, 5*time.Millisecond, func() bool { return true })
	defer w.Stop()
	err := w.Start()
	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}
}

func TestFileWatcher_StartOnce_CalledMultipleTimes(t *testing.T) {
	tmpFile := createTempFile(t, `{"test": true}`)
	w := NewFileWatcher(tmpFile, 5*time.Millisecond, func() bool { return true })
	defer w.Stop()
	err1 := w.Start()
	if err1 != nil {
		t.Fatalf("First Start failed: %v", err1)
	}
	err2 := w.Start()
	if err2 != nil {
		t.Fatalf("Second Start returned error: %v", err2)
	}
}

func TestFileWatcher_Stop_MultipleTimes(t *testing.T) {
	tmpFile := createTempFile(t, `{"test": true}`)
	w := NewFileWatcher(tmpFile, 5*time.Millisecond, func() bool { return true })
	err := w.Start()
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	w.Stop()
	w.Stop()
}

func TestFileWatcher_DetectsChange(t *testing.T) {
	tmpFile := createTempFile(t, `{"version": 1}`)
	var callCount atomic.Int32
	w := NewFileWatcher(tmpFile, 5*time.Millisecond, func() bool {
		callCount.Add(1)
		return true
	})
	defer w.Stop()
	err := w.Start()
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	err = os.WriteFile(tmpFile, []byte(`{"version": 2}`), 0644)
	if err != nil {
		t.Fatalf("Failed to write file: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	if callCount.Load() == 0 {
		t.Error("Expected onChange to be called at least once after file modification")
	}
}

func TestFileWatcher_DetectsChangeWhenMtimeUnchanged(t *testing.T) {
	tmpFile := createTempFile(t, `{"version": 1}`)
	info, err := os.Stat(tmpFile)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}

	var callCount atomic.Int32
	w := NewFileWatcher(tmpFile, 5*time.Millisecond, func() bool {
		callCount.Add(1)
		return true
	})
	defer w.Stop()
	if err := w.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(tmpFile, []byte(`{"version": 2}`), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Chtimes(tmpFile, info.ModTime(), info.ModTime()); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	if callCount.Load() == 0 {
		t.Error("Expected onChange when content changes even if mtime is unchanged")
	}
}

func TestFileWatcher_RetriesWhenOnChangeFails(t *testing.T) {
	tmpFile := createTempFile(t, `{"version": 1}`)
	var callCount atomic.Int32
	w := NewFileWatcher(tmpFile, 5*time.Millisecond, func() bool {
		n := callCount.Add(1)
		return n > 1
	})
	defer w.Stop()
	if err := w.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(tmpFile, []byte(`{"version": 2}`), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}

	deadline := time.Now().Add(80 * time.Millisecond)
	for time.Now().Before(deadline) {
		if callCount.Load() >= 2 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("Expected failed onChange to be retried, got %d calls", callCount.Load())
}

func TestFileWatcher_IgnoresUnchangedContent(t *testing.T) {
	tmpFile := createTempFile(t, `{"version": 1}`)
	var callCount atomic.Int32
	w := NewFileWatcher(tmpFile, 5*time.Millisecond, func() bool {
		callCount.Add(1)
		return true
	})
	defer w.Stop()
	if err := w.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(tmpFile, []byte(`{"version": 1}`), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	if callCount.Load() != 0 {
		t.Errorf("Expected no callbacks when content is unchanged, got %d", callCount.Load())
	}
}

func TestFileWatcher_StopPreventsCallbacks(t *testing.T) {
	tmpFile := createTempFile(t, `{"test": true}`)
	var callCount atomic.Int32
	w := NewFileWatcher(tmpFile, 5*time.Millisecond, func() bool {
		callCount.Add(1)
		return true
	})
	err := w.Start()
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	w.Stop()
	time.Sleep(10 * time.Millisecond)
	_ = os.WriteFile(tmpFile, []byte(`{"changed": true}`), 0644)
	time.Sleep(20 * time.Millisecond)
	if callCount.Load() != 0 {
		t.Errorf("Expected no callbacks after Stop, got %d", callCount.Load())
	}
}

func TestFileWatcher_FileDeletedDuringWatch(t *testing.T) {
	tmpFile := createTempFile(t, `{"test": true}`)
	var callCount atomic.Int32
	w := NewFileWatcher(tmpFile, 5*time.Millisecond, func() bool {
		callCount.Add(1)
		return true
	})
	err := w.Start()
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer w.Stop()
	os.Remove(tmpFile)
	time.Sleep(20 * time.Millisecond)
	if callCount.Load() != 0 {
		t.Errorf("Expected no callbacks when file is deleted, got %d", callCount.Load())
	}
}

func createTempFile(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "test-config.json")
	err := os.WriteFile(path, []byte(content), 0644)
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	return path
}

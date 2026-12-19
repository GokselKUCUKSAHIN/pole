package internal

import (
	"bytes"
	"fmt"
	"os"
	"sync"
	"time"
)

type FileWatcher struct {
	path          string
	onChange      func() bool
	checkInterval time.Duration
	lastContent   []byte
	done          chan struct{}
	startOnce     sync.Once
	stopOnce      sync.Once
}

func NewFileWatcher(
	path string,
	checkInterval time.Duration,
	onChange func() bool,
) *FileWatcher {
	return &FileWatcher{
		path:          path,
		onChange:      onChange,
		checkInterval: checkInterval,
		done:          make(chan struct{}),
	}
}

func (w *FileWatcher) Start() error {
	if w.onChange == nil {
		return nil
	}
	if w.checkInterval <= 0 {
		return fmt.Errorf("check interval must be positive")
	}

	var startErr error
	w.startOnce.Do(func() {
		data, err := os.ReadFile(w.path)
		if err != nil {
			startErr = err
			return
		}
		w.lastContent = append([]byte(nil), data...)

		go func() {
			now := time.Now()
			next := now.Truncate(w.checkInterval).Add(w.checkInterval)
			delay := time.Until(next)

			initialTimer := time.NewTimer(delay)
			defer initialTimer.Stop()

			select {
			case <-w.done:
				return
			case <-initialTimer.C:
			}

			w.checkAndNotify()

			ticker := time.NewTicker(w.checkInterval)
			defer ticker.Stop()

			for {
				select {
				case <-w.done:
					return
				case <-ticker.C:
					w.checkAndNotify()
				}
			}
		}()
	})

	return startErr
}

func (w *FileWatcher) Stop() {
	w.stopOnce.Do(func() {
		close(w.done)
	})
}

func (w *FileWatcher) checkAndNotify() {
	data, err := os.ReadFile(w.path)
	if err != nil {
		return
	}

	if bytes.Equal(data, w.lastContent) {
		return
	}

	if w.onChange() {
		w.lastContent = append([]byte(nil), data...)
	}
}

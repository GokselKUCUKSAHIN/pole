package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/GokselKUCUKSAHIN/pole"
)

type Flags struct {
	NewCheckout bool   `json:"newCheckout" yaml:"newCheckout" toml:"newCheckout" onChange:"OnNewCheckoutChanged"`
	MaxItems    int    `json:"maxItems" yaml:"maxItems" toml:"maxItems" onChange:"OnMaxItemsChanged"`
	Label       string `json:"label" yaml:"label" toml:"label" onChange:"OnLabelChanged"`
}

type hookEvent struct {
	Field string `json:"field"`
	Old   any    `json:"old"`
	New   any    `json:"new"`
}

type server struct {
	reader *pole.FileReader[Flags]
	mu     sync.Mutex
	hooks  []hookEvent
}

func (s *server) record(field string, old, new any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooks = append(s.hooks, hookEvent{Field: field, Old: old, New: new})
}

func (s *Flags) OnNewCheckoutChanged(old, new bool) {
	current.record("newCheckout", old, new)
}

func (s *Flags) OnMaxItemsChanged(old, new int) {
	current.record("maxItems", old, new)
}

func (s *Flags) OnLabelChanged(old, new string) {
	current.record("label", old, new)
}

var current *server

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe local /health and exit")
	flag.Parse()

	port := envOr("PORT", "8080")
	if *healthcheck {
		resp, err := http.Get("http://127.0.0.1:" + port + "/health")
		if err != nil {
			os.Exit(1)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		return
	}

	path := envOr("FLAGS_PATH", "/flags/flags.json")
	interval := 200 * time.Millisecond
	if raw := os.Getenv("CHECK_INTERVAL"); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			log.Fatalf("invalid CHECK_INTERVAL: %v", err)
		}
		interval = parsed
	}

	reader, err := pole.Read[Flags](path, pole.WithCheckInterval[Flags](interval))
	if err != nil {
		log.Fatalf("read flags: %v", err)
	}
	defer reader.Close()

	current = &server{reader: reader}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/flags", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, current.reader.Current())
	})
	mux.HandleFunc("/hooks", func(w http.ResponseWriter, _ *http.Request) {
		current.mu.Lock()
		defer current.mu.Unlock()
		writeJSON(w, current.hooks)
	})

	addr := ":" + port
	log.Printf("listening on %s watching %s", addr, path)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, fmt.Sprintf("encode: %v", err), http.StatusInternalServerError)
	}
}

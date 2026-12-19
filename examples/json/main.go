package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/GokselKUCUKSAHIN/pole"
)

type Flags struct {
	NewCheckout bool   `json:"newCheckout" onChange:"OnNewCheckoutChanged"`
	MaxItems    int    `json:"maxItems" onChange:"OnMaxItemsChanged"`
	Label       string `json:"label" onChange:"OnLabelChanged"`
}

func (f *Flags) OnNewCheckoutChanged(old, new bool) {
	fmt.Printf("newCheckout changed: %v → %v\n", old, new)
}

func (f *Flags) OnMaxItemsChanged(old int) {
	fmt.Printf("maxItems changed, previous value: %d\n", old)
}

func (f *Flags) OnLabelChanged() {
	fmt.Println("label changed")
}

func flagsPath() string {
	candidates := []string{
		"flags.json",
		filepath.Join("examples", "json", "flags.json"),
	}
	for _, path := range candidates {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return candidates[0]
}

func main() {
	path := flagsPath()
	reader, err := pole.Read[Flags](path, pole.WithCheckInterval[Flags](500*time.Millisecond))
	if err != nil {
		panic(err)
	}
	defer reader.Close()

	fmt.Printf("watching %s\n", path)
	fmt.Printf("loaded: %+v\n", reader.Current())
	fmt.Println("edit the JSON file to see reload; Ctrl+C to exit")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			fmt.Printf("current: %+v\n", reader.Current())
		case <-sig:
			fmt.Println("bye")
			return
		}
	}
}

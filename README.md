# Pole ⛳️

**Pole** is a feature flag helper for Go.
It is designed to provide dynamic, file-driven feature flag management with hot-reload support and optional per-field change hooks.

---

# Features

* Generic, type-safe flag configuration using Go generics
* File-based configuration (JSON, YAML, TOML support via extension)
* Automatic hot-reloading by polling file content
* Field-level change detection
* Reflection-based callback system (`onChange` tags)
* Minimal and dependency-light design
* Strict decoding: unknown keys return an error

---

# Installation

```bash
go get github.com/GokselKUCUKSAHIN/pole
```

---

# Supported Formats

| Format | Extensions     |
| ------ | -------------- |
| JSON   | `.json`        |
| YAML   | `.yaml`, `.yml` |
| TOML   | `.toml`        |

`T` must be a struct. File keys must match the struct tags, or the default key rules of the selected format.

---

# Quick Start

Define your feature flags as a struct:

```go
type Flags struct {
	NewCheckout bool `json:"newCheckout" yaml:"newCheckout" toml:"newCheckout" onChange:"OnNewCheckoutChanged"`
	BetaMode    bool `json:"betaMode" yaml:"betaMode" toml:"betaMode" onChange:"OnBetaModeChanged"`
}
```

Load flags from a file:

```go
func main() {
	reader, err := pole.Read[Flags]("flags.yaml")
	if err != nil {
		panic(err)
	}
	defer reader.Close()

	fmt.Println(reader.Current().BetaMode)
}
```

`Read` returns a `*FileReader[T]`. Call `Current()` whenever you need the latest values. `Current()` returns a copy, so mutating the returned struct does not change the stored flags.

The default poll interval is 5 seconds. Override it with `WithCheckInterval`:

```go
reader, err := pole.Read[Flags]("flags.yaml", pole.WithCheckInterval[Flags](time.Second))
```

Unknown keys fail by default. Allow them with `WithUnknownFields`. Reload failures are written to stdout unless `WithErrorHandler` is set:

```go
reader, err := pole.Read[Flags]("flags.yaml",
	pole.WithUnknownFields[Flags](),
	pole.WithErrorHandler[Flags](func(path string, err error) {
		log.Printf("reload %s: %v", path, err)
	}),
)
```

Call `Close()` to stop watching the file. After `Close()`, `Current()` still returns the last loaded values.

---

# Hot Reloading

Once loaded, Pole watches the file automatically.
When file content changes:

* The file is re-parsed
* The previous and new values are compared
* Changed fields trigger their associated callbacks

If a reload fails, Pole keeps the last valid values and retries on the next poll.

Unknown keys fail both the initial `Read` and later reloads, unless `WithUnknownFields` is set. Failed reloads keep the last valid values. By default the failure is written to stdout; `WithErrorHandler` receives the path and error instead.

---

# Change Handlers

You can react to flag changes using exported method hooks on `*T`.
Invalid hook names or signatures make `Read` return an error.

### Signature Options

#### No parameters

```go
func (f *Flags) OnBetaModeChanged() {
	fmt.Println("Beta mode updated")
}
```

#### Old value

```go
func (f *Flags) OnBetaModeChanged(old bool) {
	fmt.Println("Previous value:", old)
}
```

#### Old and New values

```go
func (f *Flags) OnBetaModeChanged(old, new bool) {
	fmt.Printf("Beta mode changed: %v → %v\n", old, new)
}
```

---

# Runnable Examples

Each format has its own program and flag file:

```bash
go run ./examples/json
go run ./examples/yaml
go run ./examples/toml
```

Edit `examples/json/flags.json`, `examples/yaml/flags.yaml`, or `examples/toml/flags.toml` while the matching program is running to see reload and `onChange` hooks.

---

# Configuration Examples

## JSON

```json
{
  "newCheckout": true,
  "betaMode": false
}
```

---

## YAML

```yaml
newCheckout: true
betaMode: false
```

---

## TOML

```toml
newCheckout = true
betaMode = false
```

---

# Local Integration Tests

Docker Compose starts sample apps that load JSON, YAML, and TOML flag files from a mounted volume.
The integration tests update those files on the host and assert reload, hooks, replica sync, and failed-reload recovery.

```bash
make integration
```

This builds the Compose services, runs `go test -tags=integration ./integration`, then shuts the stack down.

---

# How It Works

Pole uses a generic file reader internally that:

1. Loads configuration into a typed struct (`T`)
2. Polls the file content on the configured interval
3. On update:

    * Parses the new file
    * Compares old vs new struct values via reflection
    * Triggers `onChange` hooks for modified fields

---

# License

LGPL-2.1

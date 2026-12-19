package pole

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	"github.com/GokselKUCUKSAHIN/pole/internal"
	"gopkg.in/yaml.v3"
)

func triggerOnChange(oldObj, newObj any) {
	defer func() { recover() }()

	oldV, newV := reflect.ValueOf(oldObj), reflect.ValueOf(newObj)

	if oldV.Kind() != reflect.Pointer ||
		newV.Kind() != reflect.Pointer ||
		oldV.IsNil() ||
		newV.IsNil() {
		return
	}

	oldElem, newElem := oldV.Elem(), newV.Elem()

	if oldElem.Kind() != reflect.Struct ||
		oldElem.Type() != newElem.Type() {
		return
	}

	t := newElem.Type()

	for i := 0; i < t.NumField(); i++ {
		func() {
			defer func() { recover() }()

			methodName := t.Field(i).Tag.Get("onChange")
			if methodName == "" {
				return
			}

			oldField, newField := oldElem.Field(i).Interface(), newElem.Field(i).Interface()
			if reflect.DeepEqual(oldField, newField) {
				return
			}

			method := newV.MethodByName(methodName)
			if !method.IsValid() {
				return
			}

			switch method.Type().NumIn() {
			case 0:
				method.Call(nil)
			case 1:
				method.Call([]reflect.Value{
					reflect.ValueOf(oldField),
				})
			case 2:
				method.Call([]reflect.Value{
					reflect.ValueOf(oldField),
					reflect.ValueOf(newField),
				})
			}
		}()
	}
}

type GenericFileReader[T any] interface {
	Read(filePath string) (*T, error)
}

func unmarshalJSON(data []byte, v any, allowUnknownFields bool) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if !allowUnknownFields {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return fmt.Errorf("unexpected trailing JSON data")
	}
	return nil
}

func unmarshalYAML(data []byte, v any, allowUnknownFields bool) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(!allowUnknownFields)
	if err := dec.Decode(v); err != nil {
		return err
	}
	return nil
}

func unmarshalTOML(data []byte, v any, allowUnknownFields bool) error {
	md, err := toml.Decode(string(data), v)
	if err != nil {
		return err
	}
	if allowUnknownFields {
		return nil
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, 0, len(undecoded))
		for _, key := range undecoded {
			keys = append(keys, key.String())
		}
		return fmt.Errorf("unknown toml keys: %s", strings.Join(keys, ", "))
	}
	return nil
}

func validateStructType[T any]() error {
	t := reflect.TypeOf((*T)(nil)).Elem()
	if t.Kind() != reflect.Struct {
		return fmt.Errorf("pole: T must be a struct, got %s", t.Kind())
	}
	return nil
}

func exportedName(name string) bool {
	if name == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

func validateOnChangeHooks[T any]() error {
	t := reflect.TypeOf((*T)(nil)).Elem()
	ptrType := reflect.PointerTo(t)

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		methodName := field.Tag.Get("onChange")
		if methodName == "" {
			continue
		}
		if field.PkgPath != "" {
			return fmt.Errorf("pole: onChange on unexported field %s", field.Name)
		}
		if !exportedName(methodName) {
			return fmt.Errorf("pole: onChange method %q must be exported", methodName)
		}

		method, ok := ptrType.MethodByName(methodName)
		if !ok {
			return fmt.Errorf("pole: onChange method %s not found on *%s", methodName, t.Name())
		}

		in := method.Type.NumIn() - 1
		switch in {
		case 0:
		case 1:
			if method.Type.In(1) != field.Type {
				return fmt.Errorf("pole: onChange method %s argument type %s does not match field %s type %s",
					methodName, method.Type.In(1), field.Name, field.Type)
			}
		case 2:
			if method.Type.In(1) != field.Type || method.Type.In(2) != field.Type {
				return fmt.Errorf("pole: onChange method %s argument types do not match field %s type %s",
					methodName, field.Name, field.Type)
			}
		default:
			return fmt.Errorf("pole: onChange method %s must accept 0, 1, or 2 arguments", methodName)
		}
	}
	return nil
}

type FileReader[T any] struct {
	filePath           string
	current            *T
	lastRaw            []byte
	mu                 sync.RWMutex
	checkInterval      time.Duration
	allowUnknownFields bool
	onError            func(path string, err error)
	activeWatcher      *internal.FileWatcher
}

func (reader *FileReader[T]) Current() *T {
	reader.mu.RLock()
	defer reader.mu.RUnlock()
	return cloneStruct(reader.current)
}

func (reader *FileReader[T]) Close() {
	reader.mu.Lock()
	defer reader.mu.Unlock()
	if reader.activeWatcher != nil {
		reader.activeWatcher.Stop()
		reader.activeWatcher = nil
	}
}

func Read[T any](filePath string, opts ...func(*FileReader[T])) (*FileReader[T], error) {
	reader := &FileReader[T]{
		checkInterval: 5 * time.Second,
	}
	for _, opt := range opts {
		opt(reader)
	}
	if reader.checkInterval <= 0 {
		return nil, fmt.Errorf("pole: check interval must be positive")
	}
	if err := validateStructType[T](); err != nil {
		return nil, err
	}
	if err := validateOnChangeHooks[T](); err != nil {
		return nil, err
	}
	if err := reader.load(filePath); err != nil {
		return nil, err
	}
	return reader, nil
}

func WithCheckInterval[T any](d time.Duration) func(*FileReader[T]) {
	return func(r *FileReader[T]) {
		r.checkInterval = d
	}
}

// WithUnknownFields allows config files to contain keys that are not present on T.
// The default remains strict: unknown keys fail Read and later reloads.
func WithUnknownFields[T any]() func(*FileReader[T]) {
	return func(r *FileReader[T]) {
		r.allowUnknownFields = true
	}
}

// WithErrorHandler replaces the default stdout error log used when a reload fails.
func WithErrorHandler[T any](handler func(path string, err error)) func(*FileReader[T]) {
	return func(r *FileReader[T]) {
		r.onError = handler
	}
}

func (reader *FileReader[T]) genericReader(filePath string) (*T, []byte, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, nil, err
	}

	var conf T
	if err = reader.unmarshal(filePath, data, &conf); err != nil {
		return nil, nil, err
	}
	return &conf, data, nil
}

func (reader *FileReader[T]) unmarshal(filePath string, data []byte, v any) error {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".json":
		return unmarshalJSON(data, v, reader.allowUnknownFields)
	case ".yaml", ".yml":
		return unmarshalYAML(data, v, reader.allowUnknownFields)
	case ".toml":
		return unmarshalTOML(data, v, reader.allowUnknownFields)
	default:
		return fmt.Errorf("unknown file type %q, supported file types are: json, yaml, toml", ext)
	}
}

func (reader *FileReader[T]) reportError(err error) {
	if reader.onError != nil {
		reader.onError(reader.filePath, err)
		return
	}
	logErrorf("%s file error. file could not read. reason: %s", reader.filePath, err.Error())
}

func (reader *FileReader[T]) reload() bool {
	newFile, data, err := reader.genericReader(reader.filePath)
	if err != nil {
		reader.reportError(err)
		return false
	}

	reader.mu.Lock()
	if bytes.Equal(data, reader.lastRaw) {
		reader.mu.Unlock()
		return true
	}
	oldFile := reader.current
	reader.current = newFile
	reader.lastRaw = append([]byte(nil), data...)
	reader.mu.Unlock()

	triggerOnChange(oldFile, newFile)
	return true
}

func (reader *FileReader[T]) load(filePath string) error {
	if reader.activeWatcher != nil {
		reader.activeWatcher.Stop()
	}

	file, data, err := reader.genericReader(filePath)
	if err != nil {
		return err
	}
	reader.filePath = filePath
	reader.mu.Lock()
	reader.current = file
	reader.lastRaw = append([]byte(nil), data...)
	reader.mu.Unlock()

	watcher := internal.NewFileWatcher(filePath, reader.checkInterval, reader.reload)
	if err = watcher.Start(); err != nil {
		return fmt.Errorf("failed to start config file watcher: %w", err)
	}
	reader.activeWatcher = watcher
	return nil
}

func logErrorf(errorMessage string, args ...any) {
	msg := fmt.Sprintf(errorMessage, args...)
	ts := time.Now().UTC().Format(time.RFC3339)
	b, err := json.Marshal(map[string]any{"level": "ERROR", "msg": msg, "time": ts})
	if err != nil {
		fmt.Printf(`{"level":"ERROR","msg":"%s","time":"%s"}`, msg, ts)
		return
	}
	fmt.Println(string(b))
}

// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

package configuration

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-netcore/abs/configuration"
	"github.com/go-netcore/configuration/internal"
	"github.com/go-netcore/core"
	"github.com/go-netcore/core/IO"
	"github.com/go-netcore/core/logging"
)

const watcherProperty = "__watcher"

type sourceEntry struct {
	source    configuration.IConfigurationSource
	factory   func() configuration.IConfigurationSource
	provider  configuration.IConfigurationProvider
	watched   bool
	watchPath string
}

// Builder is implementation of IConfigurationBuilder.
type Builder struct {
	_mu          sync.Mutex
	_buildMu     sync.Mutex
	_basePath    string
	_entries     []sourceEntry
	_properties  map[string]any
	_reloadDelay time.Duration
	_handler     core.A1[configuration.IFileLoadExceptionContext]
	_watcher     *IO.FileWatcher
	_logger      logging.ILogger
}

func (t *Builder) Ctor() {
	t._entries = make([]sourceEntry, 0)
	t._properties = make(map[string]any)
	t._basePath, _ = os.Getwd()
	t._reloadDelay = 5 * time.Second
	t._watcher = core.New[*IO.FileWatcher]()
	t._logger = core.New[*logging.Logger]()
}

func (t *Builder) ReloadDelay() core.Property[time.Duration] {
	return core.PropertyFactory(func() time.Duration {
		t._mu.Lock()
		defer t._mu.Unlock()
		return t._reloadDelay
	}, func(delay time.Duration) {
		if delay <= 0 {
			panic("configuration reload delay must be positive")
		}
		t._mu.Lock()
		t._reloadDelay = delay
		t._mu.Unlock()
	})
}

// Properties returns a snapshot of the user-defined builder properties.
// Use SetProperty and GetProperty when concurrent access is possible.
func (t *Builder) Properties() map[string]any {
	t._mu.Lock()
	defer t._mu.Unlock()
	properties := make(map[string]any, len(t._properties))
	for key, value := range t._properties {
		properties[key] = value
	}
	return properties
}

// SetProperty sets a user-defined builder property under the builder lock.
func (t *Builder) SetProperty(key string, value any) {
	if key == watcherProperty {
		panic("configuration builder property is reserved: " + key)
	}
	t._mu.Lock()
	t._properties[key] = value
	t._mu.Unlock()
}

// GetProperty retrieves a user-defined builder property under the builder lock.
func (t *Builder) GetProperty(key string) (any, bool) {
	t._mu.Lock()
	defer t._mu.Unlock()
	value, ok := t._properties[key]
	return value, ok
}

// GetFileWatcher returns the builder-owned file watcher. It is intentionally
// separate from Properties so the watcher is never exposed through a mutable map.
func (t *Builder) GetFileWatcher() *IO.FileWatcher {
	return t._watcher
}

// Sources retrieve all configuration sources of the current builder.
func (t *Builder) Sources() []configuration.IConfigurationSource {
	t._mu.Lock()
	defer t._mu.Unlock()
	sources := make([]configuration.IConfigurationSource, 0, len(t._entries))
	for _, entry := range t._entries {
		if entry.source != nil {
			sources = append(sources, entry.source)
		}
	}
	return sources
}

// Add configuration source to the current builder.
func (t *Builder) Add(source configuration.IConfigurationSource) configuration.IConfigurationBuilder {
	if source == nil {
		panic("configuration source cannot be nil")
	}
	t._mu.Lock()
	defer t._mu.Unlock()
	t.prepareSourceLocked(source)
	t._entries = append(t._entries, sourceEntry{source: source})
	return t
}

func (t *Builder) prepareSourceLocked(source configuration.IConfigurationSource) {
	if source == nil {
		panic("configuration source cannot be nil")
	}
	if source.Path().Get() == "" {
		panic("configuration source path cannot be empty")
	}
	if source.BasePath().Get() == "" {
		source.BasePath().Set(t._basePath)
	}
}

// AddJsonFile load the byte stream of the JSON format file into memory
// and parse it into key value pairs.
func (t *Builder) AddJsonFile(path string, optional, reloadOnChange bool) IConfigurationBuilder {
	if path == "" {
		panic("configuration file path cannot be empty")
	}
	t.AddJsonFileByFactory(func(source configuration.IConfigurationSource) {
		source.Path().Set(path)
	}, optional, reloadOnChange)
	return t
}

// AddJsonFileByFactory load the byte stream of the JSON format file by delegation
// into memory and parse it into key value pairs.
func (t *Builder) AddJsonFileByFactory(action func(source configuration.IConfigurationSource), optional, reloadOnChange bool) IConfigurationBuilder {
	if action == nil {
		panic("configuration source factory cannot be nil")
	}
	t._mu.Lock()
	t._entries = append(t._entries, sourceEntry{
		factory: func() configuration.IConfigurationSource {
			t._mu.Lock()
			basePath := t._basePath
			t._mu.Unlock()
			source := core.New[*internal.JsonConfigurationSource](basePath, optional, reloadOnChange)
			action(source)
			return source
		},
	})
	t._mu.Unlock()
	return t
}

// SetBasePath set the root path of the configuration file.
func (t *Builder) SetBasePath(path string) configuration.IConfigurationBuilder {
	if path == "" {
		var err error
		path, err = os.Getwd()
		if err != nil {
			panic("cannot resolve configuration base path: " + err.Error())
		}
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		panic("cannot resolve configuration base path: " + err.Error())
	}
	t._mu.Lock()
	t._basePath = absolute
	t._mu.Unlock()
	return t
}

// SetFileLoadExceptionHandler set a handler for handling file read exceptions.
func (t *Builder) SetFileLoadExceptionHandler(handler core.A1[configuration.IFileLoadExceptionContext]) {
	t._mu.Lock()
	t._handler = handler
	t._mu.Unlock()
}

// GetFileLoadExceptionHandler get a handler for handling file read exceptions.
func (t *Builder) GetFileLoadExceptionHandler() core.A1[configuration.IFileLoadExceptionContext] {
	t._mu.Lock()
	defer t._mu.Unlock()
	return t._handler
}

// Build configurator root instance.
func (t *Builder) Build() configuration.IConfigurationRoot {
	t._buildMu.Lock()
	defer t._buildMu.Unlock()

	t._mu.Lock()
	entries := append([]sourceEntry(nil), t._entries...)
	basePath := t._basePath
	delay := t._reloadDelay
	t._mu.Unlock()

	// Materialize deferred sources outside the builder lock. This preserves the
	// caller's Add order and lets a source factory safely call back into Builder.
	for index := range entries {
		if entries[index].source != nil {
			continue
		}
		if entries[index].factory == nil {
			panic("configuration source entry has neither source nor factory")
		}
		source := entries[index].factory()
		if source == nil {
			panic("configuration source factory returned nil")
		}
		t.prepareSource(source, basePath)
		entries[index].source = source
		entries[index].factory = nil
	}

	t._mu.Lock()
	for index := 0; index < len(entries) && index < len(t._entries); index++ {
		t._entries[index].source = entries[index].source
		t._entries[index].factory = nil
	}
	t._mu.Unlock()

	t._mu.Lock()
	properties := make(map[string]any, len(t._properties))
	for key, value := range t._properties {
		if key == watcherProperty {
			continue
		}
		properties[key] = value
	}
	t._mu.Unlock()

	for index := range entries {
		source := entries[index].source
		provider := entries[index].provider
		if provider == nil {
			provider = source.Build(t)
			if provider == nil {
				panic(fmt.Sprintf("configuration source %q returned a nil provider", source.Path().Get()))
			}
			entries[index].provider = provider
			t.updateEntry(index, func(entry *sourceEntry) { entry.provider = provider })
		}

		if !source.ReloadOnChange().Get() {
			t.stopWatching(&entries[index])
			t.updateEntry(index, func(entry *sourceEntry) {
				entry.watched = false
				entry.watchPath = ""
			})
			continue
		}

		watchPath := sourceWatchPath(source)
		if entries[index].watched && entries[index].watchPath == watchPath {
			continue
		}
		if entries[index].watched {
			t.stopWatching(&entries[index])
			t.updateEntry(index, func(entry *sourceEntry) {
				entry.watched = false
				entry.watchPath = ""
			})
		}
		if watchPath != "" {
			t._watcher.Start(delay)
			if err := t.watch(source, provider); err != nil {
				t.reportLoadError(source, err)
			} else {
				entries[index].watched = true
				entries[index].watchPath = watchPath
				t.updateEntry(index, func(entry *sourceEntry) {
					entry.watched = true
					entry.watchPath = watchPath
				})
			}
		}
	}

	providers := make([]configuration.IConfigurationProvider, 0, len(entries))
	for _, entry := range entries {
		providers = append(providers, entry.provider)
	}
	return core.New[*Root](providers, properties)
}

func (t *Builder) prepareSource(source configuration.IConfigurationSource, basePath string) {
	if source == nil {
		panic("configuration source cannot be nil")
	}
	if source.Path().Get() == "" {
		panic("configuration source path cannot be empty")
	}
	if source.BasePath().Get() == "" {
		source.BasePath().Set(basePath)
	}
}

func (t *Builder) updateEntry(index int, update func(*sourceEntry)) {
	t._mu.Lock()
	defer t._mu.Unlock()
	if index >= len(t._entries) {
		return
	}
	update(&t._entries[index])
}

func (t *Builder) stopWatching(entry *sourceEntry) {
	if !entry.watched {
		return
	}
	if entry.watchPath != "" {
		t._watcher.Unwatch(entry.watchPath)
	}
	entry.watched = false
	entry.watchPath = ""
}

func sourceWatchPath(source configuration.IConfigurationSource) string {
	path := source.Path().Get()
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(source.BasePath().Get(), path)
}

func (t *Builder) watch(source configuration.IConfigurationSource, provider configuration.IConfigurationProvider) error {
	token, err := watchSource(source)
	if err != nil {
		return err
	}
	token.RegisterChangeCallback(func([]any) {
		defer func() {
			if recovered := recover(); recovered != nil {
				t.reportLoadError(source, fmt.Errorf("configuration reload failed: %v", recovered))
			}
		}()
		provider.Load()
	})
	return nil
}

func watchSource(source configuration.IConfigurationSource) (token core.IChangeToken, err error) {
	provider := source.FileProvider().Get()
	if provider == nil {
		return nil, fmt.Errorf("configuration source %q has no file provider", source.Path().Get())
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			token = nil
			err = fmt.Errorf("cannot watch configuration source %q: %v", source.Path().Get(), recovered)
		}
	}()
	if watchable, ok := provider.(interface {
		TryWatch() (core.IChangeToken, error)
	}); ok {
		return watchable.TryWatch()
	}
	return provider.Watch(), nil
}

func (t *Builder) reportLoadError(source configuration.IConfigurationSource, err error) {
	path := source.Path().Get()
	if !filepath.IsAbs(path) {
		path = filepath.Join(source.BasePath().Get(), path)
	}
	t._logger.Error("configuration source %s: %v", path, err)
	handler := source.OnLoadError().Get()
	if handler == nil {
		handler = t.GetFileLoadExceptionHandler()
	}
	if handler != nil {
		handler.Invoke(internal.NewFileLoadExceptionContext(path, err))
	}
}

func (t *Builder) Get() []configuration.IConfigurationSource {
	return t.Sources()
}

// Close stops the shared reload watcher. Build may be called again afterwards.
func (t *Builder) Close() error {
	t._buildMu.Lock()
	defer t._buildMu.Unlock()
	t._mu.Lock()
	paths := make([]string, 0, len(t._entries))
	for index := range t._entries {
		if !t._entries[index].watched {
			continue
		}
		if t._entries[index].watchPath != "" {
			paths = append(paths, t._entries[index].watchPath)
		}
		t._entries[index].watched = false
		t._entries[index].watchPath = ""
	}
	t._mu.Unlock()
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		t._watcher.Unwatch(path)
	}
	t._watcher.Stop()
	return nil
}

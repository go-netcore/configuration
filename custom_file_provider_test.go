// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package configuration_test

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	absconfiguration "github.com/go-netcore/abs/configuration"
	"github.com/go-netcore/core"
	"github.com/go-netcore/core/IO"
)

type customFileProvider struct {
	mu         sync.Mutex
	path       string
	token      core.IChangeToken
	afterOpen  func(int64)
	watchFunc  func() core.IChangeToken
	watchPanic bool
	calls      atomic.Int64
	watchCalls atomic.Int64
}

func (t *customFileProvider) GetFileInfo() (IO.IFileInfo, error) {
	call := t.calls.Add(1)
	t.mu.Lock()
	path := t.path
	afterOpen := t.afterOpen
	t.mu.Unlock()

	file, err := os.Open(path)
	if err != nil {
		if afterOpen != nil {
			afterOpen(call)
		}
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		if afterOpen != nil {
			afterOpen(call)
		}
		return nil, err
	}
	if afterOpen != nil {
		afterOpen(call)
	}
	return &customFileInfo{file: file, info: info}, nil
}

func (t *customFileProvider) Watch() core.IChangeToken {
	t.watchCalls.Add(1)
	t.mu.Lock()
	watchFunc := t.watchFunc
	watchPanic := t.watchPanic
	token := t.token
	t.mu.Unlock()
	if watchPanic {
		panic("custom file provider watch failure")
	}
	if watchFunc != nil {
		return watchFunc()
	}
	return token
}

func (t *customFileProvider) setPath(path string) {
	t.mu.Lock()
	t.path = path
	t.mu.Unlock()
}

type customFileInfo struct {
	file *os.File
	info os.FileInfo
}

func (t *customFileInfo) File() *os.File {
	return t.file
}

func (t *customFileInfo) FileInfo() os.FileInfo {
	return t.info
}

type manualChangeToken struct {
	changed   atomic.Bool
	mu        sync.Mutex
	callbacks []func()
}

type delayedProviderSource struct {
	absconfiguration.FileSource
	fileProvider IO.IFileProvider
}

func (t *delayedProviderSource) EnsureDefaults(absconfiguration.IConfigurationBuilder) {}

func (t *delayedProviderSource) Build(absconfiguration.IConfigurationBuilder) absconfiguration.IConfigurationProvider {
	t.FileProvider().Set(t.fileProvider)
	provider := &delayedProvider{}
	provider.Ctor()
	provider.MakeMap(map[string]any{"value": "initial"})
	return provider
}

type delayedProvider struct {
	absconfiguration.Provider
	loads atomic.Int64
}

func (t *delayedProvider) Load() {
	if t.loads.Add(1) == 1 {
		t.Set("value", "reloaded")
	}
}

func (t *delayedProvider) Type() string                                             { return "delayed" }
func (t *delayedProvider) GetSection(string) absconfiguration.IConfigurationSection { return nil }
func (t *delayedProvider) Bind(any)                                                 {}

func (t *manualChangeToken) HasChange() bool {
	return t.changed.Load()
}

func (t *manualChangeToken) RegisterChangeCallback(callback func([]any), states ...any) {
	if callback == nil {
		return
	}
	t.mu.Lock()
	t.callbacks = append(t.callbacks, func() {
		callback(states)
	})
	t.mu.Unlock()
}

func (t *manualChangeToken) fire() {
	t.changed.Store(true)
	t.mu.Lock()
	callbacks := append([]func(){}, t.callbacks...)
	t.mu.Unlock()
	for _, callback := range callbacks {
		callback()
	}
}

func TestAddJsonFileByFactoryPreservesCustomFileProvider(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"value":"disk"}`)
	customPath := filepath.Join(t.TempDir(), "custom.json")
	writeFile(t, customPath, `{"value":"custom"}`)

	token := &manualChangeToken{}
	provider := &customFileProvider{path: customPath, token: token}
	builder := newBuilder(t, directory)
	builder.AddJsonFileByFactory(func(source absconfiguration.IConfigurationSource) {
		source.Path().Set("app.json")
		source.FileProvider().Set(provider)
	}, false, true)

	root := builder.Build()
	if got := root.Get("value"); got != "custom" {
		t.Fatalf("Get(value) = %v, want custom", got)
	}
	if got, ok := root.Provider("app.json").TryGet("value"); !ok || got != "custom" {
		t.Fatalf("Provider(app.json).TryGet(value) = (%v, %v), want custom", got, ok)
	}
	if provider.calls.Load() == 0 {
		t.Fatal("custom FileProvider was not used to load the configuration")
	}
	if provider.watchCalls.Load() == 0 {
		t.Fatal("custom FileProvider.Watch was not used for reloadOnChange")
	}

	writeFile(t, customPath, `{"value":"reloaded"}`)
	token.fire()
	waitFor(t, func() bool {
		return root.Get("value") == "reloaded"
	}, "configuration reload from custom FileProvider")
}

func TestBuildRegistersWatchBeforeInitialLoad(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"value":"disk"}`)
	initialPath := filepath.Join(t.TempDir(), "initial.json")
	writeFile(t, initialPath, `{"value":"initial"}`)
	changedPath := filepath.Join(t.TempDir(), "changed.json")
	writeFile(t, changedPath, `{"value":"changed"}`)

	token := &manualChangeToken{}
	provider := &customFileProvider{path: initialPath, token: token}
	provider.afterOpen = func(call int64) {
		if call != 1 {
			return
		}
		provider.setPath(changedPath)
		token.fire()
	}

	builder := newBuilder(t, directory)
	builder.AddJsonFileByFactory(func(source absconfiguration.IConfigurationSource) {
		source.Path().Set("app.json")
		source.FileProvider().Set(provider)
	}, false, true)

	root := builder.Build()
	if provider.watchCalls.Load() == 0 {
		t.Fatal("custom FileProvider.Watch was not called before the initial load")
	}
	waitFor(t, func() bool {
		return root.Get("value") == "changed"
	}, "reload after a change during initial load")
	if got := provider.calls.Load(); got < 2 {
		t.Fatalf("custom FileProvider calls = %d, want at least 2", got)
	}
}

func TestBuildReloadsOptionalFileCreatedDuringInitialLoad(t *testing.T) {
	directory := t.TempDir()
	missingPath := filepath.Join(t.TempDir(), "missing.json")
	appearedPath := filepath.Join(t.TempDir(), "appeared.json")
	writeFile(t, appearedPath, `{"value":"appeared"}`)

	token := &manualChangeToken{}
	provider := &customFileProvider{path: missingPath, token: token}
	provider.afterOpen = func(call int64) {
		if call != 1 {
			return
		}
		provider.setPath(appearedPath)
		token.fire()
	}

	builder := newBuilder(t, directory)
	builder.AddJsonFileByFactory(func(source absconfiguration.IConfigurationSource) {
		source.Path().Set("late.json")
		source.FileProvider().Set(provider)
	}, true, true)

	root := builder.Build()
	waitFor(t, func() bool {
		return root.Get("value") == "appeared"
	}, "optional file created during initial load")
	if got := provider.calls.Load(); got < 2 {
		t.Fatalf("custom FileProvider calls = %d, want at least 2", got)
	}
}

func TestBuildReloadsWhenTokenAlreadyChangedAtRegistration(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"value":"disk"}`)
	initialPath := filepath.Join(t.TempDir(), "initial.json")
	writeFile(t, initialPath, `{"value":"initial"}`)
	changedPath := filepath.Join(t.TempDir(), "changed.json")
	writeFile(t, changedPath, `{"value":"changed"}`)

	token := &manualChangeToken{}
	token.changed.Store(true)
	provider := &customFileProvider{path: initialPath, token: token}
	provider.afterOpen = func(call int64) {
		if call == 1 {
			provider.setPath(changedPath)
		}
	}

	builder := newBuilder(t, directory)
	builder.AddJsonFileByFactory(func(source absconfiguration.IConfigurationSource) {
		source.Path().Set("app.json")
		source.FileProvider().Set(provider)
	}, false, true)

	root := builder.Build()
	waitFor(t, func() bool {
		return root.Get("value") == "changed"
	}, "reload for a token that changed before callback registration")
	if got := provider.calls.Load(); got < 2 {
		t.Fatalf("custom FileProvider calls = %d, want at least 2", got)
	}
}

func TestBuildStartsSharedWatcherAfterInitialLoads(t *testing.T) {
	directory := t.TempDir()
	watchedPath := filepath.Join(directory, "app.json")
	writeFile(t, watchedPath, `{"watched":"before"}`)
	secondPath := filepath.Join(t.TempDir(), "second.json")
	writeFile(t, secondPath, `{"other":"second"}`)

	builder := newBuilder(t, directory)
	watchedProvider := &customFileProvider{path: watchedPath}
	watchedProvider.watchFunc = func() core.IChangeToken {
		token, err := builder.GetFileWatcher().Watch(watchedPath)
		if err != nil {
			panic(err)
		}
		return token
	}

	var callsDuringBuild int64
	secondProvider := &customFileProvider{path: secondPath}
	secondProvider.afterOpen = func(call int64) {
		if call != 1 {
			return
		}
		replaceFile(t, watchedPath, `{"watched":"after"}`)
		time.Sleep(80 * time.Millisecond)
		callsDuringBuild = watchedProvider.calls.Load()
	}

	builder.AddJsonFileByFactory(func(source absconfiguration.IConfigurationSource) {
		source.Path().Set("app.json")
		source.FileProvider().Set(watchedProvider)
	}, false, true)
	builder.AddJsonFileByFactory(func(source absconfiguration.IConfigurationSource) {
		source.Path().Set("second.json")
		source.FileProvider().Set(secondProvider)
	}, false, false)

	root := builder.Build()
	if callsDuringBuild != 1 {
		t.Fatalf("watched source loaded %d times during Build, want 1", callsDuringBuild)
	}
	waitFor(t, func() bool {
		return root.Get("watched") == "after"
	}, "reload after the shared watcher starts")
}

func TestBuildReportsWatchFailureAndStillLoads(t *testing.T) {
	directory := t.TempDir()
	customPath := filepath.Join(t.TempDir(), "custom.json")
	writeFile(t, customPath, `{"value":"custom"}`)
	provider := &customFileProvider{path: customPath, watchPanic: true}

	builder := newBuilder(t, directory)
	reports := 0
	builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {
		reports++
	})
	builder.AddJsonFileByFactory(func(source absconfiguration.IConfigurationSource) {
		source.Path().Set("app.json")
		source.FileProvider().Set(provider)
	}, false, true)

	root := builder.Build()
	if got := root.Get("value"); got != "custom" {
		t.Fatalf("Get(value) = %v, want custom", got)
	}
	if reports != 1 {
		t.Fatalf("error handler calls = %d, want 1", reports)
	}
}

func TestBuildWatchesProviderConfiguredDuringSourceBuild(t *testing.T) {
	directory := t.TempDir()
	customPath := filepath.Join(t.TempDir(), "custom.json")
	writeFile(t, customPath, `{"value":"file"}`)

	token := &manualChangeToken{}
	fileProvider := &customFileProvider{path: customPath, token: token}
	source := &delayedProviderSource{fileProvider: fileProvider}
	source.FileSource.Ctor()
	source.Path().Set("delayed.json")
	source.ReloadOnChange().Set(true)

	builder := newBuilder(t, directory)
	builder.Add(source)
	root := builder.Build()
	if got := root.Get("value"); got != "initial" {
		t.Fatalf("Get(value) = %v, want initial", got)
	}
	if fileProvider.watchCalls.Load() == 0 {
		t.Fatal("provider configured during Build was not watched")
	}

	token.fire()
	waitFor(t, func() bool {
		return root.Get("value") == "reloaded"
	}, "reload from post-Build watch fallback")
}

func TestAddJsonFileByFactoryReportsCustomProviderFailureOnce(t *testing.T) {
	for _, test := range []struct {
		name     string
		optional bool
	}{
		{name: "required", optional: false},
		{name: "optional", optional: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			writeFile(t, filepath.Join(directory, "app.json"), `{"value":"disk"}`)
			provider := &customFileProvider{path: filepath.Join(t.TempDir(), "missing.json")}

			builder := newBuilder(t, directory)
			reports := 0
			builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {
				reports++
			})
			builder.AddJsonFileByFactory(func(source absconfiguration.IConfigurationSource) {
				source.Path().Set("app.json")
				source.FileProvider().Set(provider)
			}, test.optional, false)

			var root absconfiguration.IConfigurationRoot
			recovered := recoverPanic(func() {
				root = builder.Build()
			})
			if test.optional && recovered != nil {
				t.Fatalf("optional Build panicked: %v", recovered)
			}
			if !test.optional && recovered == nil {
				t.Fatal("required Build did not panic")
			}
			if provider.calls.Load() == 0 {
				t.Fatal("custom FileProvider was not used to load the configuration")
			}
			if reports != 1 {
				t.Fatalf("error handler calls = %d, want 1", reports)
			}
			if test.optional {
				if root == nil {
					t.Fatal("optional Build returned nil Root")
				}
				if _, ok := root.Provider("app.json").TryGet("value"); ok {
					t.Fatal("optional custom provider failure loaded the fallback configuration")
				}
			}
		})
	}
}

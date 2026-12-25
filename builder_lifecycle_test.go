// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package configuration

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	absconfiguration "github.com/go-netcore/abs/configuration"
	configinternal "github.com/go-netcore/configuration/internal"
	"github.com/go-netcore/core"
)

func TestFatalBuildStopsReloadRuntime(t *testing.T) {
	directory := t.TempDir()
	builder := core.New[*Builder]()
	builder.SetBasePath(directory)
	builder.ReloadDelay().Set(10 * time.Millisecond)
	builder.AddJsonFile("missing.json", false, true)

	if recovered := captureBuilderPanic(func() { builder.Build() }); recovered == nil {
		t.Fatal("Build did not panic for a required missing file")
	}

	builder._mu.Lock()
	state := builder._state
	queue := builder._reloadQueue
	watched := false
	for _, entry := range builder._entries {
		watched = watched || entry.watched
	}
	builder._mu.Unlock()

	if state != builderStateFailed {
		t.Fatalf("builder state = %d, want failed", state)
	}
	if queue != nil {
		t.Fatal("failed Build left a reload queue running")
	}
	if watched {
		t.Fatal("failed Build left a watched source registered")
	}
	if err := builder.Close(); err != nil {
		t.Fatalf("first Close after failed Build: %v", err)
	}
	if err := builder.Close(); err != nil {
		t.Fatalf("second Close after failed Build: %v", err)
	}
	builder._mu.Lock()
	state = builder._state
	builder._mu.Unlock()
	if state != builderStateFailed {
		t.Fatalf("Close changed failed state to %d", state)
	}
}

func captureBuilderPanic(action func()) (recovered any) {
	defer func() {
		recovered = recover()
	}()
	action()
	return nil
}

func assertBuilderImmutable(t *testing.T, builder *Builder, source absconfiguration.IConfigurationSource) {
	t.Helper()
	mutations := []struct {
		name   string
		mutate func()
	}{
		{name: "SetProperty", mutate: func() { builder.SetProperty("late", "value") }},
		{name: "Add", mutate: func() { builder.Add(source) }},
		{name: "AddJsonFile", mutate: func() { builder.AddJsonFile("late.json", true, false) }},
		{name: "AddJsonFileByFactory", mutate: func() {
			builder.AddJsonFileByFactory(func(absconfiguration.IConfigurationSource) {}, true, false)
		}},
		{name: "SetBasePath", mutate: func() { builder.SetBasePath(t.TempDir()) }},
		{name: "ReloadDelay", mutate: func() { builder.ReloadDelay().Set(time.Second) }},
		{name: "SetFileLoadExceptionHandler", mutate: func() {
			builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {})
		}},
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			if recovered := captureBuilderPanic(mutation.mutate); recovered == nil {
				t.Fatalf("%s did not panic after builder became immutable", mutation.name)
			}
		})
	}

	if _, ok := builder.GetProperty("late"); ok {
		t.Fatal("immutable builder unexpectedly changed a property")
	}
	if got := len(builder.Sources()); got != 1 {
		t.Fatalf("immutable builder source count = %d, want 1", got)
	}
	if got := builder.ReloadDelay().Get(); got != 10*time.Millisecond {
		t.Fatalf("immutable builder reload delay = %v, want 10ms", got)
	}
	if handler := builder.GetFileLoadExceptionHandler(); handler != nil {
		t.Fatal("immutable builder unexpectedly changed the load error handler")
	}
}

func newLifecycleSource(t *testing.T, path string, optional bool) *configinternal.JsonConfigurationSource {
	t.Helper()
	source := core.New[*configinternal.JsonConfigurationSource](t.TempDir())
	source.Path().Set(path)
	source.Optional().Set(optional)
	return source
}

func TestBuilderRejectsMutationAfterBuild(t *testing.T) {
	builder := core.New[*Builder]()
	builder.ReloadDelay().Set(10 * time.Millisecond)
	source := newLifecycleSource(t, "late.json", true)
	builder.Add(source)

	root := builder.Build()
	if root == nil {
		t.Fatal("Build returned nil Root")
	}
	defer builder.Close()

	assertBuilderImmutable(t, builder, source)
}

func TestBuilderRejectsMutationAfterFailedBuild(t *testing.T) {
	builder := core.New[*Builder]()
	builder.ReloadDelay().Set(10 * time.Millisecond)
	source := newLifecycleSource(t, "missing.json", false)
	builder.Add(source)

	if recovered := captureBuilderPanic(func() { builder.Build() }); recovered == nil {
		t.Fatal("Build did not panic for a required missing file")
	}

	assertBuilderImmutable(t, builder, source)
	if err := builder.Close(); err != nil {
		t.Fatalf("Close after failed Build: %v", err)
	}
	assertBuilderImmutable(t, builder, source)
}

func TestBuilderRejectsMutationAfterClose(t *testing.T) {
	builder := core.New[*Builder]()
	builder.ReloadDelay().Set(10 * time.Millisecond)
	source := newLifecycleSource(t, "late.json", true)
	builder.Add(source)

	if err := builder.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	assertBuilderImmutable(t, builder, source)
}

type mutationProbeSource struct {
	absconfiguration.FileSource
	mutationAllowed bool
}

func (t *mutationProbeSource) Build(builder absconfiguration.IConfigurationBuilder) absconfiguration.IConfigurationProvider {
	t.mutationAllowed = captureBuilderPanic(func() {
		builder.SetProperty("late", "value")
	}) == nil
	return nil
}

func TestBuilderRejectsMutationDuringBuild(t *testing.T) {
	builder := core.New[*Builder]()
	builder.SetBasePath(t.TempDir())
	probe := &mutationProbeSource{}
	probe.Path().Set("probe.json")
	builder.Add(probe)

	if recovered := captureBuilderPanic(func() { builder.Build() }); recovered == nil {
		t.Fatal("Build did not panic after mutation attempt during Build")
	}
	if probe.mutationAllowed {
		t.Fatal("SetProperty succeeded while Builder was building")
	}
}

func TestRootDisposeClosesBuilderRuntime(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	if err := os.WriteFile(path, []byte(`{"value":"one"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	builder := core.New[*Builder]()
	builder.SetBasePath(directory)
	builder.ReloadDelay().Set(10 * time.Millisecond)
	builder.AddJsonFile("app.json", false, true)
	root := builder.Build()

	disposer, ok := root.(core.IDisposable)
	if !ok {
		t.Fatal("Root does not implement core.IDisposable")
	}

	var wait sync.WaitGroup
	for index := 0; index < 8; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			disposer.Dispose()
		}()
	}
	wait.Wait()
	disposer.Dispose()

	builder._mu.Lock()
	state := builder._state
	queue := builder._reloadQueue
	watched := false
	for _, entry := range builder._entries {
		watched = watched || entry.watched
	}
	builder._mu.Unlock()

	if state != builderStateClosed {
		t.Fatalf("builder state = %d, want closed", state)
	}
	if queue != nil {
		t.Fatal("Root.Dispose left the reload queue running")
	}
	if watched {
		t.Fatal("Root.Dispose left a watched source registered")
	}
}

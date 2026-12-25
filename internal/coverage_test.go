// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package internal

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-netcore/abs/configuration"
	"github.com/go-netcore/core"
	"github.com/go-netcore/core/IO"
)

type coverageBuilder struct {
	initial []coverageInitialLoad
}

type coverageInitialLoad struct {
	source configuration.IConfigurationSource
	err    error
	fatal  bool
}

func (t *coverageBuilder) Properties() map[string]any { return nil }
func (t *coverageBuilder) SetProperty(string, any)    {}
func (t *coverageBuilder) GetProperty(string) (any, bool) {
	return nil, false
}
func (t *coverageBuilder) Sources() []configuration.IConfigurationSource { return nil }
func (t *coverageBuilder) Add(configuration.IConfigurationSource) configuration.IConfigurationBuilder {
	return t
}
func (t *coverageBuilder) SetBasePath(string) configuration.IConfigurationBuilder { return t }
func (t *coverageBuilder) SetFileLoadExceptionHandler(core.A1[configuration.IFileLoadExceptionContext]) {
}
func (t *coverageBuilder) GetFileLoadExceptionHandler() core.A1[configuration.IFileLoadExceptionContext] {
	return nil
}
func (t *coverageBuilder) ReloadDelay() core.Property[time.Duration] {
	return core.PropertyFactory(func() time.Duration { return time.Second }, func(time.Duration) {})
}
func (t *coverageBuilder) Build() configuration.IConfigurationRoot { return nil }
func (t *coverageBuilder) GetFileWatcher() *IO.FileWatcher         { return nil }

type integratingCoverageBuilder struct {
	*coverageBuilder
}

func (t *integratingCoverageBuilder) RegisterInitialLoadError(source configuration.IConfigurationSource, err error, fatal bool) {
	t.initial = append(t.initial, coverageInitialLoad{source: source, err: err, fatal: fatal})
}

type nilFileProvider struct{}

func (t *nilFileProvider) GetFileInfo() (IO.IFileInfo, error) { return nil, nil }
func (t *nilFileProvider) Watch() core.IChangeToken           { return nil }

func coverageSource(directory, name string, optional bool) *JsonConfigurationSource {
	source := core.New[*JsonConfigurationSource](directory, optional, false)
	source.Path().Set(name)
	source.ResolveFileProvider()
	return source
}

func TestFileLoadExceptionContextAccessors(t *testing.T) {
	want := errors.New("load failed")
	context := NewFileLoadExceptionContext("app.json", want)

	if got := context.Name(); got != "app.json" {
		t.Fatalf("Name() = %q, want app.json", got)
	}
	if got := context.Error(); !errors.Is(got, want) {
		t.Fatalf("Error() = %v, want %v", got, want)
	}
}

func TestJsonConfigurationSourceCtorInitializesFileSource(t *testing.T) {
	source := &JsonConfigurationSource{}
	source.Ctor()
	if source.Path().Get() != "" {
		t.Fatal("Ctor initialized a configuration path")
	}
}

func TestJsonConfigurationSourceBuildLoadsProvider(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "app.json"), []byte(`{"name":"service"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	source := coverageSource(directory, "app.json", false)

	provider := source.Build(&coverageBuilder{})
	if provider == nil {
		t.Fatal("Build returned a nil provider")
	}
	if !provider.(*JsonConfigurationProvider).Loaded() {
		t.Fatal("Build did not load a valid provider")
	}
	if value, ok := provider.TryGet("name"); !ok || value != "service" {
		t.Fatalf("TryGet(name) = (%v, %v), want service", value, ok)
	}
}

func TestJsonConfigurationSourceBuildRejectsNilBuilder(t *testing.T) {
	source := coverageSource(t.TempDir(), "app.json", false)
	if recovered := capturePanic(func() { source.Build(nil) }); recovered == nil {
		t.Fatal("Build did not panic for a nil builder")
	}
}

func TestJsonConfigurationSourceBuildFallbackReportsAndPanics(t *testing.T) {
	source := coverageSource(t.TempDir(), "missing.json", false)
	var reports int
	source.OnLoadError().Set(core.A1[configuration.IFileLoadExceptionContext](func(configuration.IFileLoadExceptionContext) {
		reports++
	}))

	if recovered := capturePanic(func() { source.Build(&coverageBuilder{}) }); recovered == nil {
		t.Fatal("Build did not panic for a required first-load failure")
	}
	if reports != 1 {
		t.Fatalf("error handler calls = %d, want 1", reports)
	}
}

func TestJsonConfigurationSourceBuildFallbackAllowsOptionalFailure(t *testing.T) {
	source := coverageSource(t.TempDir(), "missing.json", true)
	var reports int
	source.OnLoadError().Set(core.A1[configuration.IFileLoadExceptionContext](func(configuration.IFileLoadExceptionContext) {
		reports++
	}))

	provider := source.Build(&coverageBuilder{}).(*JsonConfigurationProvider)
	if provider.Loaded() {
		t.Fatal("optional missing file marked the provider as loaded")
	}
	if reports != 1 {
		t.Fatalf("error handler calls = %d, want 1", reports)
	}
}

func TestJsonConfigurationSourceBuildRegistersInitialError(t *testing.T) {
	source := coverageSource(t.TempDir(), "missing.json", false)
	builder := &integratingCoverageBuilder{coverageBuilder: &coverageBuilder{}}

	provider := source.Build(builder)
	if provider == nil {
		t.Fatal("Build returned a nil provider")
	}
	if len(builder.initial) != 1 {
		t.Fatalf("registered initial errors = %d, want 1", len(builder.initial))
	}
	loadError := builder.initial[0]
	if loadError.source != source || loadError.err == nil || !loadError.fatal {
		t.Fatalf("registered error = %#v, want fatal error for the configured source", loadError)
	}
}

func TestJsonConfigurationProviderMetadataAndSection(t *testing.T) {
	source := coverageSource(t.TempDir(), "app.json", false)
	provider := &JsonConfigurationProvider{}
	provider.Ctor()
	provider.Ctor_(source)
	provider.MakeMap(map[string]any{"name": "service", "nested": map[string]any{"value": "inside"}})

	if got := provider.Name(); got != "app.json" {
		t.Fatalf("Name() = %q, want app.json", got)
	}
	if got := provider.Type(); got != "json" {
		t.Fatalf("Type() = %q, want json", got)
	}
	section := provider.GetSection("nested")
	if section == nil || section.Key() != "nested" || section.Value() == "" {
		t.Fatalf("GetSection(nested) = %#v", section)
	}
}

func TestJsonConfigurationProviderBindHandlesTargets(t *testing.T) {
	source := coverageSource(t.TempDir(), "app.json", false)
	provider := core.New[*JsonConfigurationProvider](source)
	provider.MakeMap(map[string]any{"name": "service", "port": float64(8080)})

	var target struct {
		Name string `json:"name"`
		Port int    `json:"port"`
	}
	provider.Bind(&target)
	if target.Name != "service" || target.Port != 8080 {
		t.Fatalf("bound target = %#v", target)
	}

	provider.Bind(nil)
	provider.Bind(make(chan int))

	provider.MakeMap(map[string]any{"invalid": func() {}})
	provider.Bind(&target)
}

func TestJsonConfigurationProviderLoadReturnsForValidFile(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "app.json"), []byte(`{"name":"service"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	provider, _ := newTestProvider(t, directory, "app.json", false)

	provider.Load()
	if !provider.Loaded() {
		t.Fatal("Load did not mark a valid provider as loaded")
	}
}

func TestJsonConfigurationProviderLoadRejectsInvalidDocuments(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{name: "empty", content: ""},
		{name: "null", content: "null"},
		{name: "multiple values", content: `{"one":1} {"two":2}`},
		{name: "array root", content: `[]`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			if err := os.WriteFile(filepath.Join(directory, "app.json"), []byte(test.content), 0o600); err != nil {
				t.Fatal(err)
			}
			provider, _ := newTestProvider(t, directory, "app.json", false)
			if err := provider.LoadWithError(); err == nil {
				t.Fatalf("LoadWithError accepted %q", test.content)
			}
			if provider.Loaded() {
				t.Fatal("invalid document marked the provider as loaded")
			}
		})
	}
}

func TestJsonConfigurationProviderRejectsNilFileInfo(t *testing.T) {
	source := coverageSource(t.TempDir(), "app.json", false)
	source.FileProvider().Set(&nilFileProvider{})
	provider := core.New[*JsonConfigurationProvider](source)

	if err := provider.LoadWithError(); err == nil {
		t.Fatal("LoadWithError accepted a nil file info")
	}
}

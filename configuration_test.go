// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package configuration_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	absconfiguration "github.com/go-netcore/abs/configuration"
	"github.com/go-netcore/configuration"
	"github.com/go-netcore/core"
)

var writeSequence atomic.Int64

func newBuilder(t *testing.T, directory string) *configuration.Builder {
	t.Helper()
	builder := coreBuilder()
	builder.SetBasePath(directory)
	builder.ReloadDelay().Set(10 * time.Millisecond)
	t.Cleanup(func() {
		if err := builder.Close(); err != nil {
			t.Errorf("close builder: %v", err)
		}
	})
	return builder
}

func coreBuilder() *configuration.Builder {
	builder := core.New[*configuration.Builder]()
	return builder
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func replaceFile(t *testing.T, path, content string) {
	t.Helper()
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", temporary, err)
	}
	modification := time.Now().Add(time.Duration(writeSequence.Add(1)) * time.Second)
	if err := os.Chtimes(temporary, modification, modification); err != nil {
		t.Fatalf("set modification time for %s: %v", temporary, err)
	}
	if err := os.Rename(temporary, path); err != nil {
		t.Fatalf("replace %s: %v", path, err)
	}
}

func waitFor(t *testing.T, condition func() bool, description string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

func TestRootMergesProvidersAndBuilderProperties(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{
		"name": "first",
		"nested": {"value": 7},
		"ConnectionString": "database"
	}`)
	writeFile(t, filepath.Join(directory, "override.json"), `{"name": "second"}`)

	builder := newBuilder(t, directory)
	builder.SetProperty("setting", "builder")
	builder.AddJsonFile("app.json", false, false)
	builder.AddJsonFile("override.json", false, false)
	root := builder.Build()

	if got := root.Get("name"); got != "second" {
		t.Fatalf("Get(name) = %v, want second", got)
	}
	if got := root.Get("nested:value"); got != float64(7) {
		t.Fatalf("Get(nested:value) = %v, want 7", got)
	}
	if got := root.Get("setting"); got != "builder" {
		t.Fatalf("Get(setting) = %v, want builder", got)
	}
	if got := root.ConnectionString(); got != "database" {
		t.Fatalf("ConnectionString() = %q, want database", got)
	}
	if len(root.Providers()) != 2 {
		t.Fatalf("Providers() has %d entries, want 2", len(root.Providers()))
	}
	if root.Provider("app.json") == nil || root.Provider("override.json") == nil {
		t.Fatal("provider names are not indexed by source path")
	}

	root.Set("name", "manual")
	if got := root.Get("name"); got != "manual" {
		t.Fatalf("Get(name) after Set = %v, want manual", got)
	}
	if value, ok := root.Provider("app.json").TryGet("name"); !ok || value != "manual" {
		t.Fatalf("provider name after Set = (%v, %v), want manual", value, ok)
	}
}

func TestRootNestedValuesAreSnapshots(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"nested":{"value":"original"}}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("app.json", false, false)
	root := builder.Build()

	nested := root.Get("nested").(map[string]any)
	nested["value"] = "mutated"
	value := root.Get("nested").(map[string]any)["value"]
	if value != "original" {
		t.Fatalf("nested root value leaked through Get: %v", value)
	}

	provider := root.Provider("app.json")
	providerValue, _ := provider.TryGet("nested")
	providerValue.(map[string]any)["value"] = "mutated"
	value = root.Get("nested").(map[string]any)["value"]
	if value != "original" {
		t.Fatalf("nested provider value leaked: %v", value)
	}
}

func TestJsonProviderSectionNavigation(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"section":{"nested":{"value":7}}}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("app.json", false, false)
	root := builder.Build()

	section := root.Provider("app.json").GetSection("section")
	if section == nil {
		t.Fatal("section is nil")
	}
	nested := section.GetSection("nested")
	if nested == nil || nested.Value() == "null" {
		t.Fatalf("nested section is not usable: %#v", nested)
	}
	bound := map[string]int{}
	nested.Bind(&bound)
	if bound["value"] != 7 {
		t.Fatalf("nested section bind = %v, want value 7", bound)
	}
}

func TestConnectionStringUsesLastProvider(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "one.json"), `{"ConnectionString":"first"}`)
	writeFile(t, filepath.Join(directory, "two.json"), `{"ConnectionString":"second"}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("one.json", false, false)
	builder.AddJsonFile("two.json", false, false)
	root := builder.Build()

	if got := root.ConnectionString(); got != "second" {
		t.Fatalf("ConnectionString() = %q, want second", got)
	}
}

func TestBuilderPropertyOverridesProvider(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"urls":"file-value"}`)

	builder := newBuilder(t, directory)
	builder.SetProperty("urls", "runtime-value")
	builder.AddJsonFile("app.json", false, false)
	root := builder.Build()

	if got := root.Get("urls"); got != "runtime-value" {
		t.Fatalf("Get(urls) = %v, want explicit runtime-value", got)
	}
}

func TestBuilderPropertiesAreSnapshots(t *testing.T) {
	builder := coreBuilder()
	snapshot := builder.Properties()
	snapshot["setting"] = "snapshot-only"

	if _, ok := builder.GetProperty("setting"); ok {
		t.Fatal("mutating Properties() snapshot changed builder properties")
	}

	builder.SetProperty("setting", "builder")
	root := builder.Build()
	if got := root.Get("setting"); got != "builder" {
		t.Fatalf("Get(setting) = %v, want builder", got)
	}
}

func TestBuilderPropertiesConcurrentSetAndBuild(t *testing.T) {
	builder := coreBuilder()
	builder.AddJsonFile("missing.json", true, false)

	var wait sync.WaitGroup
	wait.Add(2)
	go func() {
		defer wait.Done()
		for index := 0; index < 1000; index++ {
			builder.SetProperty("setting", index)
		}
	}()
	go func() {
		defer wait.Done()
		for index := 0; index < 1000; index++ {
			_ = builder.Build()
		}
	}()
	wait.Wait()
}

func TestMixedSourceAddOrderIsPreserved(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "pending.json"), `{"order":"file"}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("pending.json", false, false)
	source := &orderSource{value: "direct"}
	source.Path().Set("direct")
	builder.Add(source)
	root := builder.Build()

	if got := root.Get("order"); got != "direct" {
		t.Fatalf("Get(order) = %v, want direct from the last source", got)
	}
}

func TestJsonSourceAddedAfterDirectSourceWins(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "pending.json"), `{"order":"file"}`)

	builder := newBuilder(t, directory)
	source := &orderSource{value: "direct"}
	source.Path().Set("direct")
	builder.Add(source)
	builder.AddJsonFile("pending.json", false, false)
	root := builder.Build()

	if got := root.Get("order"); got != "file" {
		t.Fatalf("Get(order) = %v, want file from the last source", got)
	}
}

func TestBuilderReusesSourcesProvidersAndWatchers(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"value":"initial"}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("app.json", false, false)
	first := builder.Build()
	firstProvider := first.Provider("app.json")
	builder.SetProperty("late", "setting")
	second := builder.Build()

	if got := len(builder.Sources()); got != 1 {
		t.Fatalf("Sources() length = %d, want 1", got)
	}
	if got := len(second.Providers()); got != 1 {
		t.Fatalf("Providers() length after second Build = %d, want 1", got)
	}
	if second.Provider("app.json") != firstProvider {
		t.Fatal("second Build rebuilt the provider instead of reusing it")
	}
	if first.Get("late") != nil {
		t.Fatal("first Root observed a property added after it was built")
	}
	if got := second.Get("late"); got != "setting" {
		t.Fatalf("second Root late property = %v, want setting", got)
	}
}

func TestBuildAfterAddingSourceIncludesOnlyNewProviderInNewRoot(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "one.json"), `{"one":"1"}`)
	writeFile(t, filepath.Join(directory, "two.json"), `{"two":"2"}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("one.json", false, false)
	first := builder.Build()
	builder.AddJsonFile("two.json", false, false)
	second := builder.Build()

	if len(first.Providers()) != 1 || first.Get("two") != nil {
		t.Fatal("first Root unexpectedly contains the source added later")
	}
	if len(second.Providers()) != 2 || second.Get("two") != "2" {
		t.Fatal("second Root does not contain the source added after first Build")
	}
}

func TestSetBasePathAppliesToPendingJsonSource(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "late.json"), `{"value":"loaded"}`)

	builder := newBuilder(t, t.TempDir())
	builder.AddJsonFile("late.json", false, false)
	builder.SetBasePath(directory)
	root := builder.Build()

	if got := root.Get("value"); got != "loaded" {
		t.Fatalf("Get(value) = %v, want loaded", got)
	}
}

func TestRequiredMissingFilePanicsAndReportsError(t *testing.T) {
	builder := newBuilder(t, t.TempDir())
	var captured absconfiguration.IFileLoadExceptionContext
	builder.SetFileLoadExceptionHandler(func(context absconfiguration.IFileLoadExceptionContext) {
		captured = context
	})
	builder.AddJsonFile("missing.json", false, false)

	defer func() {
		if recover() == nil {
			t.Fatal("Build did not panic for a required missing file")
		}
		if captured == nil {
			t.Fatal("missing required file did not invoke the load error handler")
		}
	}()
	builder.Build()
}

func TestSourceHandlerTakesPrecedenceOverGlobalHandler(t *testing.T) {
	builder := newBuilder(t, t.TempDir())
	var global, local int
	builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {
		global++
	})
	builder.AddJsonFileByFactory(func(source absconfiguration.IConfigurationSource) {
		source.Path().Set("missing.json")
		source.OnLoadError().Set(core.A1[absconfiguration.IFileLoadExceptionContext](func(absconfiguration.IFileLoadExceptionContext) {
			local++
		}))
	}, false, false)

	defer func() {
		if recover() == nil {
			t.Fatal("Build did not panic for a required missing file")
		}
		if local != 1 || global != 0 {
			t.Fatalf("handlers invoked local=%d global=%d, want local=1 global=0", local, global)
		}
	}()
	builder.Build()
}

func TestMalformedAndTrailingJsonPanics(t *testing.T) {
	for name, content := range map[string]string{
		"malformed": `{"value":}`,
		"trailing":  `{"value":"first"} {"value":"second"}`,
		"null":      `null`,
	} {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			writeFile(t, filepath.Join(directory, "app.json"), content)
			builder := newBuilder(t, directory)
			builder.AddJsonFile("app.json", false, false)
			defer func() {
				if recover() == nil {
					t.Fatal("Build did not panic for invalid JSON")
				}
			}()
			builder.Build()
		})
	}
}

func TestOptionalMissingFileBecomesAvailableAfterReload(t *testing.T) {
	directory := t.TempDir()
	builder := newBuilder(t, directory)
	builder.AddJsonFile("late.json", true, true)
	root := builder.Build()

	if root.Provider("late.json") == nil {
		t.Fatal("optional missing provider is not indexed by its source path")
	}
	if root.Get("value") != nil {
		t.Fatal("optional missing file unexpectedly supplied a value")
	}

	replaceFile(t, filepath.Join(directory, "late.json"), `{"value":"appeared"}`)
	waitFor(t, func() bool { return root.Get("value") == "appeared" }, "optional file to be loaded after creation")
}

func TestReloadOnChangeKeepsLastGoodConfiguration(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	writeFile(t, path, `{"value":"one"}`)

	builder := newBuilder(t, directory)
	errors := make(chan absconfiguration.IFileLoadExceptionContext, 4)
	builder.SetFileLoadExceptionHandler(func(context absconfiguration.IFileLoadExceptionContext) {
		select {
		case errors <- context:
		default:
		}
	})
	builder.AddJsonFile("app.json", false, true)
	root := builder.Build()

	replaceFile(t, path, `{"value":"two"}`)
	waitFor(t, func() bool { return root.Get("value") == "two" }, "valid configuration reload")

	replaceFile(t, path, `{"value":}`)
	select {
	case <-errors:
	case <-time.After(3 * time.Second):
		t.Fatal("invalid reload did not report an error")
	}
	if got := root.Get("value"); got != "two" {
		t.Fatalf("Get(value) after invalid reload = %v, want last good value two", got)
	}
}

func TestBuildAfterCloseRestartsReloadWatcher(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	writeFile(t, path, `{"value":"one"}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("app.json", false, true)
	_ = builder.Build()
	if err := builder.Close(); err != nil {
		t.Fatal(err)
	}
	root := builder.Build()

	replaceFile(t, path, `{"value":"two"}`)
	waitFor(t, func() bool { return root.Get("value") == "two" }, "reload watcher to restart after Close")
}

func TestBuildAfterCloseDoesNotAccumulateReloadCallbacks(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	writeFile(t, path, `{"value":"one"}`)

	builder := newBuilder(t, directory)
	var reloads atomic.Int64
	builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {
		reloads.Add(1)
	})
	builder.AddJsonFile("app.json", false, true)
	_ = builder.Build()
	if err := builder.Close(); err != nil {
		t.Fatal(err)
	}
	_ = builder.Build()

	replaceFile(t, path, `{"value":}`)
	waitFor(t, func() bool { return reloads.Load() > 0 }, "reload callback")
	time.Sleep(100 * time.Millisecond)
	if got := reloads.Load(); got != 1 {
		t.Fatalf("one file change caused %d reload callbacks, want 1", got)
	}
}

func TestRootConcurrentBuildGetSetAndReload(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"value":"initial"}`)
	builder := newBuilder(t, directory)
	builder.AddJsonFile("app.json", false, false)
	root := builder.Build()

	var wait sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wait.Add(1)
		go func(worker int) {
			defer wait.Done()
			for index := 0; index < 300; index++ {
				switch worker % 4 {
				case 0:
					root.Set("value", fmt.Sprintf("%d-%d", worker, index))
				case 1:
					_ = root.Get("value")
					_ = root.ConnectionString()
				case 2:
					root.Reload()
				default:
					_ = builder.Build()
				}
			}
		}(worker)
	}
	wait.Wait()
}

type orderSource struct {
	absconfiguration.FileSource
	value string
}

func (t *orderSource) Build(absconfiguration.IConfigurationBuilder) absconfiguration.IConfigurationProvider {
	provider := &orderProvider{name: "order-" + t.value, typ: "order"}
	provider.Provider.Ctor()
	provider.MakeMap(map[string]any{"order": t.value})
	return provider
}

type orderProvider struct {
	absconfiguration.Provider
	name string
	typ  string
}

func (t *orderProvider) Name() string { return t.name }
func (t *orderProvider) Type() string { return t.typ }
func (t *orderProvider) GetSection(string) absconfiguration.IConfigurationSection {
	return nil
}
func (t *orderProvider) Load()    {}
func (t *orderProvider) Bind(any) {}

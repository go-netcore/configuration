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

type snapshotConfig struct {
	Values []string
	Lookup map[string]int
}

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
	if err := replaceFileResult(path, content); err != nil {
		t.Fatal(err)
	}
}

func replaceFileResult(path, content string) error {
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, []byte(content), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", temporary, err)
	}
	modification := time.Now().Add(time.Duration(writeSequence.Add(1)) * time.Second)
	if err := os.Chtimes(temporary, modification, modification); err != nil {
		return fmt.Errorf("set modification time for %s: %w", temporary, err)
	}
	if err := os.Rename(temporary, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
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

func recoverPanic(action func()) (recovered any) {
	defer func() {
		recovered = recover()
	}()
	action()
	return nil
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

func TestJsonProviderSectionRefreshesAfterReload(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	writeFile(t, path, `{"section":{"name":"initial","nested":{"value":7}}}`)

	builder := newBuilder(t, directory)
	errors := make(chan absconfiguration.IFileLoadExceptionContext, 2)
	builder.SetFileLoadExceptionHandler(func(context absconfiguration.IFileLoadExceptionContext) {
		select {
		case errors <- context:
		default:
		}
	})
	builder.AddJsonFile("app.json", false, false)
	root := builder.Build()

	section := root.Provider("app.json").GetSection("section")
	if section == nil {
		t.Fatal("section is nil")
	}
	name := section.GetSection("name")
	nested := section.GetSection("nested")
	if name == nil || nested == nil {
		t.Fatal("nested sections are nil")
	}
	if got := name.Value(); got != "initial" {
		t.Fatalf("initial name = %q, want initial", got)
	}
	bound := map[string]int{}
	nested.Bind(&bound)
	if bound["value"] != 7 {
		t.Fatalf("initial nested bind = %v, want value 7", bound)
	}

	replaceFile(t, path, `{"section":{"name":"updated","nested":{"value":9}}}`)
	root.Reload()
	waitFor(t, func() bool { return root.Get("section:name") == "updated" }, "section value reload")
	if got := name.Value(); got != "updated" {
		t.Fatalf("name after reload = %q, want updated", got)
	}
	bound = map[string]int{}
	nested.Bind(&bound)
	if bound["value"] != 9 {
		t.Fatalf("nested bind after reload = %v, want value 9", bound)
	}

	replaceFile(t, path, `{"section":{"name":"final"}}`)
	root.Reload()
	waitFor(t, func() bool { return root.Get("section:name") == "final" }, "section child removal reload")
	if got := nested.Value(); got != "null" {
		t.Fatalf("removed nested value = %q, want null", got)
	}
	if child := section.GetSection("nested"); child != nil {
		t.Fatalf("removed nested section = %#v, want nil", child)
	}

	replaceFile(t, path, `{"section":}`)
	root.Reload()
	select {
	case <-errors:
	case <-time.After(3 * time.Second):
		t.Fatal("invalid reload did not report an error")
	}
	if got := name.Value(); got != "final" {
		t.Fatalf("name after invalid reload = %q, want final", got)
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

func TestBuilderPropertiesDeepCopyMutableValues(t *testing.T) {
	builder := coreBuilder()
	input := map[string]any{
		"section": map[string]any{"value": "initial"},
		"items":   []string{"one"},
		"typed":   map[string][]int{"numbers": []int{1, 2}},
	}
	builder.SetProperty("config", input)
	input["section"].(map[string]any)["value"] = "input-mutated"
	input["items"].([]string)[0] = "input-mutated"
	input["typed"].(map[string][]int)["numbers"][0] = 99

	value, ok := builder.GetProperty("config")
	if !ok {
		t.Fatal("GetProperty(config) missing")
	}
	current := value.(map[string]any)
	if got := current["section"].(map[string]any)["value"]; got != "initial" {
		t.Fatalf("nested value = %v, want initial", got)
	}
	if got := current["items"].([]string)[0]; got != "one" {
		t.Fatalf("slice value = %q, want one", got)
	}
	if got := current["typed"].(map[string][]int)["numbers"][0]; got != 1 {
		t.Fatalf("typed slice value = %d, want 1", got)
	}

	current["section"].(map[string]any)["value"] = "get-mutated"
	current["items"].([]string)[0] = "get-mutated"
	current["typed"].(map[string][]int)["numbers"][0] = 100

	value, _ = builder.GetProperty("config")
	current = value.(map[string]any)
	if got := current["section"].(map[string]any)["value"]; got != "initial" {
		t.Fatalf("nested value after GetProperty mutation = %v, want initial", got)
	}
	if got := current["items"].([]string)[0]; got != "one" {
		t.Fatalf("slice value after GetProperty mutation = %q, want one", got)
	}

	properties := builder.Properties()
	properties["config"].(map[string]any)["items"].([]string)[0] = "properties-mutated"
	value, _ = builder.GetProperty("config")
	if got := value.(map[string]any)["items"].([]string)[0]; got != "one" {
		t.Fatalf("slice value after Properties mutation = %q, want one", got)
	}

	root := builder.Build()
	rootValue := root.Get("config").(map[string]any)
	if got := rootValue["section"].(map[string]any)["value"]; got != "initial" {
		t.Fatalf("root property value = %v, want initial", got)
	}
	rootValue["section"].(map[string]any)["value"] = "root-mutated"
	if got := root.Get("config").(map[string]any)["section"].(map[string]any)["value"]; got != "initial" {
		t.Fatalf("root property value after mutation = %v, want initial", got)
	}
}

func TestRootSetDeepCopyMutableValues(t *testing.T) {
	builder := coreBuilder()
	root := builder.Build()
	input := map[string]any{
		"nested": map[string]any{"value": "initial"},
		"items":  []int{1, 2},
	}
	root.Set("config", input)
	input["nested"].(map[string]any)["value"] = "input-mutated"
	input["items"].([]int)[0] = 99

	current := root.Get("config").(map[string]any)
	if got := current["nested"].(map[string]any)["value"]; got != "initial" {
		t.Fatalf("override value = %v, want initial", got)
	}
	if got := current["items"].([]int)[0]; got != 1 {
		t.Fatalf("override slice value = %d, want 1", got)
	}

	current["nested"].(map[string]any)["value"] = "get-mutated"
	current["items"].([]int)[0] = 100
	current = root.Get("config").(map[string]any)
	if got := current["nested"].(map[string]any)["value"]; got != "initial" {
		t.Fatalf("override value after mutation = %v, want initial", got)
	}
	if got := current["items"].([]int)[0]; got != 1 {
		t.Fatalf("override slice value after mutation = %d, want 1", got)
	}
}

func TestConfigurationSnapshotsCopyStructFieldsAndNilContainers(t *testing.T) {
	builder := coreBuilder()
	root := builder.Build()
	input := snapshotConfig{
		Values: []string{"one"},
		Lookup: map[string]int{"one": 1},
	}
	root.Set("struct", input)
	input.Values[0] = "input-mutated"
	input.Lookup["one"] = 99

	current := root.Get("struct").(snapshotConfig)
	if current.Values[0] != "one" || current.Lookup["one"] != 1 {
		t.Fatalf("struct snapshot = %#v, want original values", current)
	}
	current.Values[0] = "get-mutated"
	current.Lookup["one"] = 100
	again := root.Get("struct").(snapshotConfig)
	if again.Values[0] != "one" || again.Lookup["one"] != 1 {
		t.Fatalf("struct snapshot after mutation = %#v, want original values", again)
	}

	var nilSlice []string
	root.Set("nil", map[string]any{"slice": nilSlice})
	if got := root.Get("nil").(map[string]any)["slice"].([]string); got != nil {
		t.Fatalf("nil slice snapshot = %#v, want nil", got)
	}
}

func TestConfigurationSnapshotsAreConcurrentlySafe(t *testing.T) {
	builder := coreBuilder()
	builder.SetProperty("config", map[string]any{"items": []int{0}})
	root := builder.Build()

	var wait sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wait.Add(2)
		go func() {
			defer wait.Done()
			for index := 0; index < 200; index++ {
				value := root.Get("config").(map[string]any)
				value["items"].([]int)[0] = index
			}
		}()
		go func() {
			defer wait.Done()
			for index := 0; index < 200; index++ {
				_ = root.Get("config")
			}
		}()
	}
	wait.Wait()
}

func TestBuilderPropertiesConcurrentSetBeforeBuild(t *testing.T) {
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
			_ = builder.ReloadDelay().Get()
		}
	}()
	wait.Wait()
	root := builder.Build()
	if root == nil {
		t.Fatal("Build returned nil Root")
	}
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

func TestBuilderRejectsSecondBuild(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"value":"initial"}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("app.json", false, false)
	root := builder.Build()
	if root == nil {
		t.Fatal("Build returned nil Root")
	}
	if recovered := recoverPanic(func() { builder.Build() }); recovered == nil {
		t.Fatal("second Build did not panic")
	}
}

func TestConcurrentBuildAllowsOnlyOneRoot(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"value":"initial"}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("app.json", false, false)

	var successes, failures atomic.Int64
	start := make(chan struct{})
	var wait sync.WaitGroup
	for index := 0; index < 8; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			if recovered := recoverPanic(func() { builder.Build() }); recovered != nil {
				failures.Add(1)
				return
			}
			successes.Add(1)
		}()
	}
	close(start)
	wait.Wait()

	if got := successes.Load(); got != 1 {
		t.Fatalf("successful Build calls = %d, want 1", got)
	}
	if got := failures.Load(); got != 7 {
		t.Fatalf("panicking Build calls = %d, want 7", got)
	}
}

func TestBuildUsesAllSourcesAddedBeforeBuild(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "one.json"), `{"one":"1"}`)
	writeFile(t, filepath.Join(directory, "two.json"), `{"two":"2"}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("one.json", false, false)
	builder.AddJsonFile("two.json", false, false)
	root := builder.Build()

	if len(root.Providers()) != 2 || root.Get("two") != "2" {
		t.Fatal("Root does not contain both sources added before Build")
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

	if recovered := recoverPanic(func() { builder.Build() }); recovered == nil {
		t.Fatal("Build did not panic for a required missing file")
	}
	if captured == nil {
		t.Fatal("missing required file did not invoke the load error handler")
	}
	if recovered := recoverPanic(func() { builder.Build() }); recovered == nil {
		t.Fatal("second Build after a fatal load failure did not panic")
	}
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
			if recovered := recoverPanic(func() { builder.Build() }); recovered == nil {
				t.Fatal("Build did not panic for invalid JSON")
			}
			if recovered := recoverPanic(func() { builder.Build() }); recovered == nil {
				t.Fatal("second Build after invalid JSON did not panic")
			}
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

func TestInitialLoadErrorIsReportedOnce(t *testing.T) {
	builder := newBuilder(t, t.TempDir())
	var reports atomic.Int64
	builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {
		reports.Add(1)
	})
	builder.AddJsonFile("missing.json", true, false)
	builder.Build()

	if got := reports.Load(); got != 1 {
		t.Fatalf("initial load error reports = %d, want 1", got)
	}
}

func TestInitialLoadErrorHandlerCanCloseBuilder(t *testing.T) {
	builder := newBuilder(t, t.TempDir())
	closed := make(chan error, 1)
	builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {
		closed <- builder.Close()
	})
	builder.AddJsonFile("missing.json", false, false)

	buildResult := make(chan any, 1)
	go func() {
		buildResult <- recoverPanic(func() { builder.Build() })
	}()

	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close() from initial load handler: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("initial load handler deadlocked while calling Close")
	}

	select {
	case recovered := <-buildResult:
		if recovered == nil {
			t.Fatal("Build did not panic for a required missing file")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Build did not finish after the initial load handler called Close")
	}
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

func TestRootReloadUsesWorkerAndReportsErrors(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	writeFile(t, path, `{"value":"one"}`)

	builder := newBuilder(t, directory)
	errors := make(chan absconfiguration.IFileLoadExceptionContext, 1)
	builder.SetFileLoadExceptionHandler(func(context absconfiguration.IFileLoadExceptionContext) {
		select {
		case errors <- context:
		default:
		}
	})
	builder.AddJsonFile("app.json", false, false)
	root := builder.Build()

	replaceFile(t, path, `{"value":"two"}`)
	root.Reload()
	waitFor(t, func() bool { return root.Get("value") == "two" }, "manual root reload")

	replaceFile(t, path, `{"value":}`)
	root.Reload()
	select {
	case <-errors:
	case <-time.After(3 * time.Second):
		t.Fatal("manual root reload did not report an error")
	}
	if got := root.Get("value"); got != "two" {
		t.Fatalf("manual reload kept value %v, want last-good value two", got)
	}
}

func TestReloadErrorHandlerCanCloseBuilder(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	writeFile(t, path, `{"value":"one"}`)

	builder := newBuilder(t, directory)
	closed := make(chan error, 1)
	builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {
		closed <- builder.Close()
	})
	builder.AddJsonFile("app.json", false, true)
	builder.Build()

	replaceFile(t, path, `{"value":}`)
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close() from reload handler: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reload handler deadlocked while calling Close")
	}
}

func TestReloadHandlerPanicDoesNotStopWorker(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	writeFile(t, path, `{"value":"one"}`)

	builder := newBuilder(t, directory)
	var reports atomic.Int64
	builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {
		if reports.Add(1) == 1 {
			panic("reload handler failure")
		}
	})
	builder.AddJsonFile("app.json", false, true)
	root := builder.Build()

	replaceFile(t, path, `{"value":}`)
	waitFor(t, func() bool { return reports.Load() == 1 }, "first reload error handler")

	replaceFile(t, path, `{"value":"recovered"}`)
	waitFor(t, func() bool { return root.Get("value") == "recovered" }, "reload after handler panic")

	replaceFile(t, path, `{"value":}`)
	waitFor(t, func() bool { return reports.Load() == 2 }, "second reload error handler")
}

func TestReloadKeepsFinalStateWhenHandlerBlocks(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	writeFile(t, path, `{"value":"one"}`)

	builder := newBuilder(t, directory)
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {
		once.Do(func() { close(entered) })
		<-release
	})
	builder.AddJsonFile("app.json", false, true)
	root := builder.Build()

	replaceFile(t, path, `{"value":}`)
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("reload error handler was not entered")
	}

	replaceFile(t, path, `{"value":"intermediate"}`)
	replaceFile(t, path, `{"value":"final"}`)
	close(release)

	waitFor(t, func() bool { return root.Get("value") == "final" }, "final state after coalesced reload")
}

func TestCloseDoesNotWaitForBlockedReloadHandler(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	writeFile(t, path, `{"value":"one"}`)

	builder := newBuilder(t, directory)
	entered := make(chan struct{})
	release := make(chan struct{})
	handlerDone := make(chan struct{})
	builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {
		defer close(handlerDone)
		select {
		case <-entered:
		default:
			close(entered)
		}
		<-release
	})
	builder.AddJsonFile("app.json", false, true)
	builder.Build()

	replaceFile(t, path, `{"value":}`)
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("reload error handler was not entered")
	}

	closed := make(chan error, 1)
	go func() { closed <- builder.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close(): %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close waited for a blocked reload handler")
	}
	close(release)
	select {
	case <-handlerDone:
	case <-time.After(3 * time.Second):
		t.Fatal("blocked reload handler did not exit")
	}
}

func TestConcurrentCloseIsIdempotent(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	writeFile(t, path, `{"value":"initial"}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("app.json", false, true)
	builder.Build()

	var wait sync.WaitGroup
	writeErrors := make(chan error, 1)
	wait.Add(2)
	go func() {
		defer wait.Done()
		for index := 0; index < 50; index++ {
			content := `{"value":"valid"}`
			if index%2 == 1 {
				content = `{"value":}`
			}
			if err := replaceFileResult(path, content); err != nil {
				select {
				case writeErrors <- err:
				default:
				}
				return
			}
		}
	}()
	go func() {
		defer wait.Done()
		for index := 0; index < 100; index++ {
			if err := builder.Close(); err != nil {
				t.Errorf("Close(): %v", err)
				return
			}
		}
	}()
	wait.Wait()
	select {
	case err := <-writeErrors:
		t.Fatal(err)
	default:
	}
}

func TestBuildAfterClosePanics(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"value":"one"}`)

	builder := newBuilder(t, directory)
	builder.AddJsonFile("app.json", false, true)
	_ = builder.Build()
	if err := builder.Close(); err != nil {
		t.Fatal(err)
	}
	if recovered := recoverPanic(func() { builder.Build() }); recovered == nil {
		t.Fatal("Build after Close did not panic")
	}
}

func TestOneFileChangeTriggersOneReloadCallback(t *testing.T) {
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

	replaceFile(t, path, `{"value":}`)
	waitFor(t, func() bool { return reloads.Load() > 0 }, "reload callback")
	time.Sleep(100 * time.Millisecond)
	if got := reloads.Load(); got != 1 {
		t.Fatalf("one file change caused %d reload callbacks, want 1", got)
	}
}

func TestRootConcurrentGetSetReloadAndClose(t *testing.T) {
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
					_ = builder.Close()
				}
			}
		}(worker)
	}
	wait.Wait()
}

func TestRootDisposeIsNoopWithoutBuilder(t *testing.T) {
	var root absconfiguration.IConfigurationRoot = core.New[*configuration.Root]()
	disposer, ok := root.(core.IDisposable)
	if !ok {
		t.Fatal("Root does not implement core.IDisposable")
	}

	disposer.Dispose()
	disposer.Dispose()
	root.Set("value", "kept")
	if got := root.Get("value"); got != "kept" {
		t.Fatalf("Get(value) after Dispose = %v, want kept", got)
	}
}

func TestRootDisposeStopsFileWatcher(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	writeFile(t, path, `{"value":"one"}`)

	builder := newBuilder(t, directory)
	var reports atomic.Int64
	builder.SetFileLoadExceptionHandler(func(absconfiguration.IFileLoadExceptionContext) {
		reports.Add(1)
	})
	builder.AddJsonFile("app.json", false, true)
	root := builder.Build()
	disposer, ok := root.(core.IDisposable)
	if !ok {
		t.Fatal("Root does not implement core.IDisposable")
	}

	replaceFile(t, path, `{"value":"two"}`)
	waitFor(t, func() bool { return root.Get("value") == "two" }, "configuration reload before Dispose")

	disposer.Dispose()
	replaceFile(t, path, `{"value":}`)
	time.Sleep(100 * time.Millisecond)

	if got := reports.Load(); got != 0 {
		t.Fatalf("reload error reports after Dispose = %d, want 0", got)
	}
	if got := root.Get("value"); got != "two" {
		t.Fatalf("Get(value) after Dispose = %v, want two", got)
	}
}

func TestRootReloadAfterCloseDoesNotLoadSynchronously(t *testing.T) {
	for _, test := range []struct {
		name  string
		close func(*testing.T, *configuration.Builder, absconfiguration.IConfigurationRoot)
	}{
		{
			name: "builder close",
			close: func(t *testing.T, builder *configuration.Builder, _ absconfiguration.IConfigurationRoot) {
				t.Helper()
				if err := builder.Close(); err != nil {
					t.Fatalf("Close(): %v", err)
				}
			},
		},
		{
			name: "root dispose",
			close: func(t *testing.T, _ *configuration.Builder, root absconfiguration.IConfigurationRoot) {
				t.Helper()
				disposer, ok := root.(core.IDisposable)
				if !ok {
					t.Fatal("Root does not implement core.IDisposable")
				}
				disposer.Dispose()
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			builder := newBuilder(t, t.TempDir())
			source := &blockingReloadSource{}
			source.Path().Set("blocking")
			builder.Add(source)
			root := builder.Build()
			test.close(t, builder, root)

			done := make(chan struct{})
			go func() {
				root.Reload()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(500 * time.Millisecond):
				close(source.provider.release)
				t.Fatal("Root.Reload blocked after the builder stopped")
			}
			if got := source.provider.loads.Load(); got != 0 {
				t.Fatalf("provider Load calls after close = %d, want 0", got)
			}
		})
	}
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

type blockingReloadSource struct {
	absconfiguration.FileSource
	provider *blockingReloadProvider
}

func (t *blockingReloadSource) Build(absconfiguration.IConfigurationBuilder) absconfiguration.IConfigurationProvider {
	provider := &blockingReloadProvider{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	provider.Provider.Ctor()
	provider.MakeMap(map[string]any{"value": "initial"})
	t.provider = provider
	return provider
}

type blockingReloadProvider struct {
	absconfiguration.Provider
	entered chan struct{}
	release chan struct{}
	loads   atomic.Int64
}

func (*blockingReloadProvider) Name() string { return "blocking" }
func (*blockingReloadProvider) Type() string { return "blocking" }
func (*blockingReloadProvider) GetSection(string) absconfiguration.IConfigurationSection {
	return nil
}
func (t *blockingReloadProvider) Load() {
	t.loads.Add(1)
	select {
	case <-t.entered:
	default:
		close(t.entered)
	}
	<-t.release
}
func (*blockingReloadProvider) Bind(any) {}

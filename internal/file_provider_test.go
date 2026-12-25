// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package internal

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/go-netcore/abs/configuration"
	"github.com/go-netcore/core"
	"github.com/go-netcore/core/IO"
)

type stubFileProvider struct {
	path       string
	calls      int
	watchCalls int
	token      core.IChangeToken
}

func (t *stubFileProvider) GetFileInfo() (IO.IFileInfo, error) {
	t.calls++
	file, err := os.Open(t.path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return &stubFileInfo{file: file, info: info}, nil
}

func (t *stubFileProvider) Watch() core.IChangeToken {
	t.watchCalls++
	return t.token
}

type stubFileInfo struct {
	file *os.File
	info os.FileInfo
}

func (t *stubFileInfo) File() *os.File {
	return t.file
}

func (t *stubFileInfo) FileInfo() os.FileInfo {
	return t.info
}

func writeStubJSON(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestJsonConfigurationSourceBuildPreservesCustomFileProvider(t *testing.T) {
	directory := t.TempDir()
	writeStubJSON(t, filepath.Join(directory, "app.json"), `{"value":"disk"}`)
	customPath := filepath.Join(t.TempDir(), "custom.json")
	writeStubJSON(t, customPath, `{"value":"custom"}`)

	provider := &stubFileProvider{path: customPath}
	source := core.New[*JsonConfigurationSource](directory, false, false)
	source.Path().Set("app.json")
	source.FileProvider().Set(provider)

	built := source.Build(&coverageBuilder{}).(*JsonConfigurationProvider)
	if got := source.FileProvider().Get(); got != provider {
		t.Fatalf("FileProvider() = %#v, want the configured custom provider", got)
	}
	if provider.calls == 0 {
		t.Fatal("custom FileProvider was not used to load the configuration")
	}
	if !built.Loaded() {
		t.Fatal("Build did not mark the provider as loaded")
	}
	if value, ok := built.TryGet("value"); !ok || value != "custom" {
		t.Fatalf("TryGet(value) = (%v, %v), want custom", value, ok)
	}
}

func TestJsonConfigurationSourceBuildInitializesMissingFileProvider(t *testing.T) {
	directory := t.TempDir()
	writeStubJSON(t, filepath.Join(directory, "app.json"), `{"value":"disk"}`)

	source := core.New[*JsonConfigurationSource](directory, false, false)
	source.Path().Set("app.json")
	if source.FileProvider().Get() != nil {
		t.Fatal("new source unexpectedly has a FileProvider")
	}

	built := source.Build(&coverageBuilder{}).(*JsonConfigurationProvider)
	if got := source.FileProvider().Get(); got != &source.FileSource {
		t.Fatalf("FileProvider() = %#v, want the embedded default FileSource", got)
	}
	if value, ok := built.TryGet("value"); !ok || value != "disk" {
		t.Fatalf("TryGet(value) = (%v, %v), want disk", value, ok)
	}
}

func TestJsonConfigurationSourceBuildReportsCustomProviderFailureOnce(t *testing.T) {
	for _, test := range []struct {
		name     string
		optional bool
	}{
		{name: "required", optional: false},
		{name: "optional", optional: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			writeStubJSON(t, filepath.Join(directory, "app.json"), `{"value":"disk"}`)
			provider := &stubFileProvider{path: filepath.Join(t.TempDir(), "missing.json")}

			source := core.New[*JsonConfigurationSource](directory, test.optional, false)
			source.Path().Set("app.json")
			source.FileProvider().Set(provider)
			reports := 0
			source.OnLoadError().Set(core.A1[configuration.IFileLoadExceptionContext](func(configuration.IFileLoadExceptionContext) {
				reports++
			}))

			var built configuration.IConfigurationProvider
			recovered := capturePanic(func() {
				built = source.Build(&coverageBuilder{})
			})
			if test.optional && recovered != nil {
				t.Fatalf("optional Build panicked: %v", recovered)
			}
			if !test.optional && recovered == nil {
				t.Fatal("required Build did not panic")
			}
			if provider.calls == 0 {
				t.Fatal("custom FileProvider was not used to load the configuration")
			}
			if reports != 1 {
				t.Fatalf("error handler calls = %d, want 1", reports)
			}
			if test.optional {
				if built == nil || built.(*JsonConfigurationProvider).Loaded() {
					t.Fatal("optional custom provider failure loaded the fallback configuration")
				}
			}
		})
	}
}

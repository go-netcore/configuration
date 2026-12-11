// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package internal

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-netcore/abs/configuration"
	"github.com/go-netcore/core"
)

func newTestProvider(t *testing.T, directory, name string, optional bool) (*JsonConfigurationProvider, *JsonConfigurationSource) {
	t.Helper()
	source := core.New[*JsonConfigurationSource](directory, optional, false)
	source.Path().Set(name)
	source.ResolveFileProvider()
	return core.New[*JsonConfigurationProvider](source), source
}

func capturePanic(action func()) (recovered any) {
	defer func() {
		recovered = recover()
	}()
	action()
	return nil
}

func TestLoadWithErrorReturnsWithoutInvokingErrorHandler(t *testing.T) {
	provider, source := newTestProvider(t, t.TempDir(), "missing.json", false)
	var reports atomic.Int64
	source.OnLoadError().Set(core.A1[configuration.IFileLoadExceptionContext](func(configuration.IFileLoadExceptionContext) {
		reports.Add(1)
	}))

	if err := provider.LoadWithError(); err == nil {
		t.Fatal("LoadWithError returned nil for a missing file")
	}
	if got := reports.Load(); got != 0 {
		t.Fatalf("LoadWithError invoked the handler %d time(s), want 0", got)
	}
	if provider.Loaded() {
		t.Fatal("failed first load marked the provider as loaded")
	}
	if source.OnLoadError().Get() == nil {
		t.Fatal("LoadWithError did not restore the source error handler")
	}
}

func TestFailedReloadKeepsLastGoodSnapshot(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "app.json")
	if err := os.WriteFile(path, []byte(`{"value":"good"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	provider, _ := newTestProvider(t, directory, "app.json", false)
	if err := provider.LoadWithError(); err != nil {
		t.Fatalf("initial LoadWithError: %v", err)
	}

	if err := os.WriteFile(path, []byte(`{"value":}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := provider.LoadWithError(); err == nil {
		t.Fatal("LoadWithError returned nil for malformed JSON")
	}
	if value, ok := provider.TryGet("value"); !ok || value != "good" {
		t.Fatalf("snapshot after failed reload = (%v, %v), want good", value, ok)
	}
}

func TestLoadReportsOnceAndPanicsForRequiredFirstFailure(t *testing.T) {
	provider, source := newTestProvider(t, t.TempDir(), "missing.json", false)
	var reports atomic.Int64
	source.OnLoadError().Set(core.A1[configuration.IFileLoadExceptionContext](func(configuration.IFileLoadExceptionContext) {
		reports.Add(1)
	}))

	if recovered := capturePanic(provider.Load); recovered == nil {
		t.Fatal("Load did not panic for a required missing file")
	}
	if got := reports.Load(); got != 1 {
		t.Fatalf("Load reported the error %d time(s), want 1", got)
	}
}

func TestLoadInvokesHandlerOutsideProviderLoadLock(t *testing.T) {
	provider, source := newTestProvider(t, t.TempDir(), "missing.json", true)
	handlerDone := make(chan struct{})
	source.OnLoadError().Set(core.A1[configuration.IFileLoadExceptionContext](func(configuration.IFileLoadExceptionContext) {
		_ = provider.Loaded()
		close(handlerDone)
	}))

	finished := make(chan struct{})
	go func() {
		defer close(finished)
		provider.Load()
	}()

	select {
	case <-handlerDone:
	case <-time.After(3 * time.Second):
		t.Fatal("error handler blocked on the provider load lock")
	}
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("optional Load did not finish after reporting its error")
	}
}

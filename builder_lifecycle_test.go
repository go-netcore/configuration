// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package configuration

import (
	"testing"
	"time"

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

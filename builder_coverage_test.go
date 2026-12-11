// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package configuration_test

import (
	"path/filepath"
	"testing"
)

func TestBuilderSourcesAndGetExposeConfiguredSources(t *testing.T) {
	directory := t.TempDir()
	writeFile(t, filepath.Join(directory, "app.json"), `{"value":"loaded"}`)

	builder := newBuilder(t, directory)
	source := &orderSource{value: "direct"}
	source.Path().Set("direct")
	builder.Add(source)
	builder.AddJsonFile("app.json", false, false)

	if sources := builder.Sources(); len(sources) != 1 || sources[0] != source {
		t.Fatalf("Sources() before Build = %#v, want the materialized direct source", sources)
	}
	if sources := builder.Get(); len(sources) != 1 || sources[0] != source {
		t.Fatalf("Get() before Build = %#v, want the materialized direct source", sources)
	}

	root := builder.Build()
	if root == nil {
		t.Fatal("Build returned nil Root")
	}
	sources := builder.Sources()
	if len(sources) != 2 {
		t.Fatalf("Sources() after Build has %d entries, want 2", len(sources))
	}
	if got := sources[1].Path().Get(); got != "app.json" {
		t.Fatalf("materialized JSON source path = %q, want app.json", got)
	}
	if sources[0] != source {
		t.Fatal("Sources() after Build did not preserve source order")
	}
}

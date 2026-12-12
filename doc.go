// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

// Package configuration provides the JSON-backed implementation of the
// configuration abstractions in github.com/go-netcore/abs/configuration.
//
// The module loads JSON files, exposes values through Root.Get and Section,
// and can reload watched files after they change. It does not start an
// application or define a configuration file format beyond JSON object loading.
//
// # Requirements
//
// Go 1.21 or later, github.com/go-netcore/abs v1.0.4 or a compatible version,
// and github.com/go-netcore/core v1.0.4 or a compatible version are required.
//
// # How to build
//
// The Builder struct is a default implementation of IConfigurationBuilder.
// Each Builder permits exactly one successful Build. A successful instance can
// be closed, but it cannot be rebuilt; a fatal first-load failure is also a
// terminal state.
//
//	builder := core.New[*Builder]()
//	defer builder.Close()
//	builder.SetBasePath(".")
//	builder.AddJsonFile("settings.json", false, true)
//
//	root := builder.Build()
//	value := root.Get("your:key")
//
//	provider := root.Provider("settings.json")
//	if value, ok := provider.TryGet("your:key"); ok {
//		fmt.Println(value)
//	}
//
// # Precedence
//
// Root.Set values take precedence over builder properties, which take
// precedence over providers. Providers are queried in reverse registration
// order, so the source added last wins. Nested JSON objects are available both
// as maps and as colon-separated keys such as "logging:level".
//
// # Reload and errors
//
// ReloadDelay is the file-status polling interval, not a debounce applied after
// a change. When reloadOnChange is true, Builder registers the source with its
// shared polling watcher. Watcher callbacks only enqueue providers; a dedicated
// serial worker loads configuration and reports reload errors through the source
// handler, then through the builder-level handler. A required source reports its
// first-load failure after Build releases its lock and then panics. The Builder
// stops its watcher and reload worker and enters a non-retryable failed state;
// a failed reload keeps the last successfully loaded configuration snapshot.
// Call Builder.Close when the builder and its shared file watcher are no longer
// needed. Close is idempotent, does not wait for an in-flight user handler, and
// does not make a closed or failed Builder buildable again.
//
// # Concurrency
//
// Builder property access and Root reads and writes are synchronized.
// Properties returns a snapshot; use SetProperty and GetProperty when
// concurrent access is possible. Builder-owned watcher state is never exposed
// through the property map.
//
// # Core Objects
//
//	IConfigurationBuilder
//	Builder
//	IConfiguration
//	Root
package configuration

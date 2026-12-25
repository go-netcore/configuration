// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

// Package configuration provides the JSON-backed implementation of the
// configuration abstractions in github.com/go-netcore/abs/configuration.
//
// The module loads JSON files, exposes values through Root.Get and
// provider-scoped Section values, and can reload watched files after they
// change. It does not start an application or define a configuration file
// format beyond JSON object loading and colon-separated key flattening.
//
// # Requirements
//
// Go 1.21 or later, github.com/go-netcore/abs v1.0.8 or a compatible version,
// and github.com/go-netcore/core v1.0.8 or a compatible version are required.
//
// # How to build
//
// The Builder struct is a default implementation of IConfigurationBuilder.
// Each Builder permits exactly one successful Build. A successful instance can
// be closed, but it cannot be rebuilt; a fatal first-load failure is also a
// terminal state. A Builder is mutable only in the Created state. Build switches
// it to Building and freezes the Builder's own configuration entry points;
// subsequent calls to SetProperty, Add, AddJsonFile, AddJsonFileByFactory,
// SetBasePath, ReloadDelay().Set, or SetFileLoadExceptionHandler panic.
// Read-only queries and Close remain available. The freeze does not cover source
// objects returned by Sources; callers must not mutate their properties after
// Build. Configure the load error handler before calling Build.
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
// order, so the source added last wins for each flattened key. Overlays do not
// recursively merge parent maps: Root.Get("server") returns the raw parent map
// only from the last provider that owns "server", while child keys such as
// "server:host" and "server:port" may still resolve from different providers.
// String values set on Root are propagated to all providers once; a later
// provider reload may restore the file value, while the Root override remains
// authoritative. Nested JSON objects are available both as maps and as
// colon-separated keys such as "logging:level". Provider(name) looks up a
// provider by its Name(); for the built-in JSON provider this is the source
// Path() value verbatim, not a normalized basename. Section values are
// provider-scoped and Root does not expose GetSection.
//
// # Reload and errors
//
// ReloadDelay is the file-status polling interval, not a debounce applied after
// a change. A custom FileProvider configured on a source is preserved during
// Build and supplies file content and change tokens; loading, JSON decoding,
// and error dispatch remain centralized in the configuration source and
// Builder. The default FileSource uses the shared polling watcher. When
// reloadOnChange is true, Builder establishes each watch baseline and registers
// its callback before the initial load, activates the watches after Build, and
// starts the shared polling watcher only after all watches are registered.
// Changes during startup therefore trigger one coalesced reload instead of being
// lost. A custom token must invoke registered callbacks when it changes;
// HasChange is checked once during registration to catch an already-changed
// state. Sources that set their FileProvider only inside Build fall back to
// post-build watch registration. Watcher callbacks only enqueue providers; a
// dedicated serial worker loads configuration and reports reload errors through
// the source handler, falling back to the builder-level handler. A required
// source reports its first-load failure after Build releases its lock and then
// panics. The Builder stops its watcher and reload worker and enters a
// non-retryable failed state; a failed reload keeps the last successfully loaded
// configuration snapshot. Call Builder.Close when the builder and its shared
// file watcher are no longer needed. Close is idempotent, does not wait for an
// in-flight user handler, and does not make a closed or failed Builder buildable
// again. A Failed Builder remains Failed after Close; a Created or Built Builder
// becomes Closed. Build releases its build lock before invoking first-load error
// handlers, so those handlers may call Close. The Root returned by Build
// implements core.IDisposable; Dispose delegates to Builder.Close and is
// idempotent. A Root constructed directly without a Builder has a no-op Dispose.
// After the owning Builder is closed or the Root is disposed, Reload drops
// requests and logs a warning instead of loading synchronously; synchronous
// fallback is reserved for a Root constructed without a Builder.
//
// # Concurrency
//
// Builder property access and Root reads and writes are synchronized.
// Properties returns a deep snapshot; use SetProperty and GetProperty when
// concurrent access is possible. The built-in JSON provider returns copied
// maps, slices, and arrays; custom providers must guarantee their own snapshots
// and thread safety. Builder-owned watcher state is never exposed through the
// property map.
//
// # Core Objects
//
//	IConfigurationBuilder
//	Builder
//	IConfiguration
//	Root
package configuration

# GO-NETCORE JSON Configuration

[![Go Reference](https://pkg.go.dev/badge/github.com/go-netcore/configuration.svg)](https://pkg.go.dev/github.com/go-netcore/configuration)
[![Go 1.21+](https://img.shields.io/badge/Go-1.21%2B-00ADD8?logo=go&style=flat-square)](https://go.dev/dl/)
[![Apache-2.0 License](https://img.shields.io/badge/license-Apache--2.0-blue.svg?style=flat-square)](LICENSE)
[![Latest Tag](https://img.shields.io/github/v/tag/go-netcore/configuration.svg?style=flat-square)](https://github.com/go-netcore/configuration/tags)

<div align="left">

[中文](README.md) | English

</div>

`configuration` provides a JSON-file implementation of the contracts in `github.com/go-netcore/abs/configuration`. It supports ordered per-key source overlays, nested keys, provider-scoped section binding, and file-change reloads. It does not start an application or manage the application host lifecycle.

## Requirements

- Go 1.21 or later.
- `github.com/go-netcore/abs v1.0.9` or a compatible version.
- `github.com/go-netcore/core v1.0.8` or a compatible version.

## Installation

```bash
go get github.com/go-netcore/configuration@latest
```

## Quick Start

```go
package main

import (
	"fmt"

	"github.com/go-netcore/configuration"
	"github.com/go-netcore/core"
)

func main() {
	builder := core.New[*configuration.Builder]()
	defer builder.Close()

	builder.SetBasePath(".")
	builder.AddJsonFile("appsettings.json", false, true)

	root := builder.Build()
	fmt.Println(root.Get("logging:level"))
}
```

`appsettings.json`:

```json
{
  "logging": {
    "level": "info"
  },
  "ConnectionString": "Server=localhost;Database=app"
}
```

`root.Get("logging:level")` reads a nested value; in this single-file example, `root.Get("logging")` returns that provider's raw child map. `root.ConnectionString()` reads the conventional connection-string key.

## Precedence

Values are resolved from highest to lowest priority:

1. Runtime overrides written by `Root.Set`.
2. Builder properties written by `Builder.SetProperty`.
3. Configuration providers in reverse registration order, so the source added last wins.

For string values, `Root.Set` also writes the value to every provider; non-string values remain root-level overrides only. This propagation is one-shot: a later provider reload may restore the file value, while the Root override layer continues to take precedence.

Multiple sources overlay configuration per flattened key and do not recursively merge parent maps. For example, if one source supplies `server:host` and a later source supplies `server:port`, both child keys are readable, but `root.Get("server")` returns only the raw child map from the last provider that owns the `server` key. `Section` instances are provider-scoped and do not merge across providers.

## External Configuration File Rules

- JSON literal keys may contain `:`, but a literal key containing `:` must not collide, after expansion, with another literal key or nested path. For example, in `{"a":{"b":1},"a:b":2}` both the nested path and the literal key produce `a:b`; the final value depends on map iteration order and either value may overwrite the other.

## Features

- `AddJsonFile(path, optional, reloadOnChange)` loads a JSON file.
- `AddJsonFileByFactory` configures the built-in JSON file source during Build, for example by setting its path or `FileProvider`. A provider set through `FileProvider()` is preserved during `Build` and supplies file content and change tokens. JSON decoding, snapshot replacement, and error reporting remain centralized in the source and Builder; the disk source is used when no provider is set. Use `Add` for a completely custom source.
- `Add(source)` registers an external `IConfigurationSource`. A custom source can create and load its own `IConfigurationProvider` during `Build` (for example, for YAML or another custom file format) and shares the same registration order, precedence, file watching, reload, and error-handling pipeline as built-in sources; file-based sources can embed `github.com/go-netcore/abs/configuration.FileSource` to reuse the default file-reading and watch behavior.
- `ReloadDelay` controls the file-status polling interval, defaults to five seconds, and can only be set in the `Created` state. It is the check interval, not a debounce delay after a change.
- `SetFileLoadExceptionHandler` receives file-load and reload errors; it must be configured in the `Created` state, and calling it once the Builder enters `Building` or later panics.
- `Provider(name)` looks up a provider by its `Name()`; the built-in JSON provider uses the source's `Path()` value verbatim rather than a normalized basename. After `AddJsonFile("configs/app.json", ...)`, use `root.Provider("configs/app.json")`. `Root` does not expose `GetSection`; use `root.Provider(name).GetSection("section").Bind(&cfg)` for provider-scoped nested navigation and object binding.
- `Close` stops the shared watcher and reload worker. Each `Builder` can successfully build once and cannot be built again after Close.
- The `Root` returned by `Builder.Build()` implements `core.IDisposable`; calling `Dispose()` idempotently stops that builder's shared watcher and reload worker. A `Root` constructed directly without a builder has a no-op `Dispose()`.

## Reload and Errors

- A required file (`optional=false`) panics on its first load failure and leaves the `Builder` in a non-retryable failed state; a missing optional file is allowed at startup.
- First-load errors invoke the configured error handler synchronously after Build releases its build lock. Reload errors are processed asynchronously by a dedicated serial worker, logged, and keep the last successfully loaded snapshot.
- A source-specific error handler takes precedence over the builder-level handler.
- File watching is polling-based and compares modification time and file size. Same-size rewrites within a very short interval may be missed.
- Watcher callbacks only perform a non-blocking enqueue. They never load configuration or invoke user handlers, and a handler panic does not stop later reloads.
- A source with `reloadOnChange` enabled establishes its watch baseline and registers its callback before the initial load. Changes during loading or before callback registration trigger one coalesced reload after `Build`, and the shared `FileWatcher` starts only after all watches are registered. A file updated during the initial load may cause one extra reload, but the change is not lost.
- A custom `FileProvider` supplies file content and change tokens; loading, JSON decoding, and error reporting remain centralized in the source and Builder. Its change token must invoke registered callbacks when the file changes. Builder checks `HasChange()` only once during registration to catch a change that already occurred. Third-party sources that set their provider only inside `Build` fall back to post-build watch registration.

## Concurrency and Lifetime

`Builder` protects construction, property, and watch state with internal locks. `Properties()` returns a snapshot; concurrent writes must use `SetProperty`. `Root.Get`, `Set`, `Provider`, and `Providers` may be called concurrently (custom providers must be thread-safe). `Root.Reload` enqueues providers on the same serial worker used for file reloads, so returning from Reload does not mean loading has completed. `Close` is serialized with `Build` for state transitions and runtime teardown; `Build` releases its build lock before synchronously invoking first-load error handlers, so those handlers may call `Close`. `Root.Dispose()` exposes the same shutdown through `core.IDisposable` and is idempotent. After the owning Builder is closed or the Root is disposed, `Root.Reload()` drops the request and logs a warning instead of loading synchronously; synchronous fallback is reserved for a Root constructed without a Builder.

The `Builder` lifecycle states are `Created`, `Building`, `Built`, `Failed`, and `Closed`. The normal build paths are `Created -> Building -> Built` and `Created -> Building -> Failed`; `Created` and `Built` may transition directly to `Closed`, while `Failed` is terminal and `Close` only tears down runtime state without changing `Failed`. Each instance permits exactly one successful `Build`; another `Build` in the `Built`, `Failed`, or `Closed` state panics. A fatal first-load failure immediately stops the watcher and reload worker and leaves the instance marked `Failed`. `Close` is idempotent, does not revive a failed instance, and does not wait for an in-flight user error handler. Reloads still in the internal pending queue are discarded and their count is logged during shutdown; tasks already dequeued by the worker but not yet executed produce a generic stop warning.

A `Builder` is mutable only in the `Created` state. `Build` freezes the Builder's own configuration entry points when the state switches to `Building`; subsequent calls to `SetProperty`, `Add`, `AddJsonFile`, `AddJsonFileByFactory`, `SetBasePath`, `ReloadDelay().Set`, or `SetFileLoadExceptionHandler` panic. Read-only queries and `Close` remain available. This freeze does not cover the source objects returned by `Sources()`; their `Path`, `BasePath`, `FileProvider`, `OnLoadError`, and similar properties remain mutable and can affect later reloads, so callers must not mutate them after Build.

Callers should treat configuration values as read-only snapshots. Root and Builder reads and writes copy nested maps, slices, arrays, and exported fields of value-type structs; the built-in JSON provider also copies maps, slices, and arrays before returning them. `Root` does not copy values returned by custom `IConfigurationProvider` implementations again, so custom providers must guarantee snapshots and thread safety themselves. Pointers, channels, functions, and other reference types are not cloned recursively and must remain immutable. Code must not rely on object identity or on values surviving reloads as the same object.

## Current Limitations

- JSON files have no configured size limit. Duplicate literal keys within the same JSON object retain the standard library's last-value-wins behavior, but full-key collisions created by configuration-path expansion (for example, a nested `a` -> `b` and a literal `a:b` both producing `a:b`) are not covered by that guarantee.
- The `IConfigurationRoot` interface itself does not declare `Close`; callers that only hold it can assert `core.IDisposable` and call `Dispose()`, while `Builder.Close` remains the explicit shutdown entry point.
- `ReloadDelay` can only be configured in the `Created` state; calling its setter once the Builder enters `Building` or later panics.

## Documentation

- [API Reference](https://pkg.go.dev/github.com/go-netcore/configuration)
- [Guides](https://doc.go-netcore.net/en/configuration)
- [Source Repository](https://github.com/go-netcore/configuration)

## License

This project is licensed under the [Apache License 2.0](LICENSE).

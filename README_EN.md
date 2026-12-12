# GO-NETCORE JSON Configuration

[![Go Reference](https://pkg.go.dev/badge/github.com/go-netcore/configuration.svg)](https://pkg.go.dev/github.com/go-netcore/configuration)
[![Go 1.21+](https://img.shields.io/badge/Go-1.21%2B-00ADD8?logo=go&style=flat-square)](https://go.dev/dl/)
[![Apache-2.0 License](https://img.shields.io/badge/license-Apache--2.0-blue.svg?style=flat-square)](LICENSE)
[![Latest Tag](https://img.shields.io/github/v/tag/go-netcore/configuration.svg?style=flat-square)](https://github.com/go-netcore/configuration/tags)

<div align="left">

[中文](README.md) | English

</div>

`configuration` provides a JSON-file implementation of the contracts in `github.com/go-netcore/abs/configuration`. It supports ordered source overlays, nested keys, section binding, and file-change reloads. It does not start an application or manage the application host lifecycle.

## Requirements

- Go 1.21 or later.
- `github.com/go-netcore/abs v1.0.4` or a compatible version.
- `github.com/go-netcore/core v1.0.4` or a compatible version.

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

`root.Get("logging:level")` reads a nested value, while `root.Get("logging")` returns the corresponding map. `root.ConnectionString()` reads the conventional connection-string key.

## Precedence

Values are resolved from highest to lowest priority:

1. Runtime overrides written by `Root.Set`.
2. Builder properties written by `Builder.SetProperty`.
3. Configuration providers in reverse registration order, so the source added last wins.

For string values, `Root.Set` also writes the value to every provider; non-string values remain root-level overrides only.

## Features

- `AddJsonFile(path, optional, reloadOnChange)` loads a JSON file.
- `AddJsonFileByFactory` configures a custom file source during Build.
- `ReloadDelay` controls the file-status polling interval and defaults to five seconds. It is the check interval, not a debounce delay after a change.
- `SetFileLoadExceptionHandler` receives file-load and reload errors.
- `Provider(name)` resolves a provider by configuration-file name; `GetSection` supports nested navigation and object binding.
- `Close` stops the shared watcher and reload worker. Each `Builder` can successfully build once and cannot be built again after Close.

## Reload and Errors

- A required file (`optional=false`) panics on its first load failure and leaves the `Builder` in a non-retryable failed state; a missing optional file is allowed at startup.
- First-load errors invoke the configured error handler synchronously after Build releases its build lock. Reload errors are processed asynchronously by a dedicated serial worker, logged, and keep the last successfully loaded snapshot.
- A source-specific error handler takes precedence over the builder-level handler.
- File watching is polling-based and compares modification time and file size. Same-size rewrites within a very short interval may be missed.
- Watcher callbacks only perform a non-blocking enqueue. They never load configuration or invoke user handlers, and a handler panic does not stop later reloads.

## Concurrency and Lifetime

`Builder` protects construction, property, and watch state with internal locks. `Properties()` returns a snapshot; concurrent writes must use `SetProperty`. `Root.Get`, `Set`, `Provider`, and `Providers` may be called concurrently. `Root.Reload` enqueues providers on the same serial worker used for file reloads, so returning from Reload does not mean loading has completed. `Close` and `Build` are serialized.

The `Builder` lifecycle is `Created -> Building -> Built/Failed -> Closed`. Each instance permits exactly one successful `Build`; another `Build` in the `Built`, `Failed`, or `Closed` state panics. A fatal first-load failure immediately stops the watcher and reload worker and leaves the instance marked `Failed`. `Close` is idempotent, does not revive a failed instance, and does not wait for an in-flight user error handler. Pending reloads are discarded and logged during shutdown.

Callers should treat configuration values as read-only snapshots. Provider reads copy nested maps and slices; code must not rely on object identity or on values surviving reloads as the same object.

## Current Limitations

- JSON files have no configured size limit, and duplicate keys retain the standard library's last-value-wins behavior.
- `IConfigurationRoot` has no independent Close contract; the file watcher is stopped through `Builder.Close`.
- `ReloadDelay` must be configured before `Build`; changing it afterwards does not alter the active watcher interval.

## Documentation

- [API Reference](https://pkg.go.dev/github.com/go-netcore/configuration)
- [Guides](https://doc.go-netcore.net/en/configuration)
- [Source Repository](https://github.com/go-netcore/configuration)

## License

This project is licensed under the [Apache License 2.0](LICENSE).

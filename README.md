# GO-NETCORE JSON 配置实现

[![Go Reference](https://pkg.go.dev/badge/github.com/go-netcore/configuration.svg)](https://pkg.go.dev/github.com/go-netcore/configuration)
[![Go 1.21+](https://img.shields.io/badge/Go-1.21%2B-00ADD8?logo=go&style=flat-square)](https://go.dev/dl/)
[![Apache-2.0 License](https://img.shields.io/badge/license-Apache--2.0-blue.svg?style=flat-square)](LICENSE)
[![Latest Tag](https://img.shields.io/github/v/tag/go-netcore/configuration.svg?style=flat-square)](https://github.com/go-netcore/configuration/tags)

<div align="left">

中文 | [English](README_EN.md)

</div>

`configuration` 提供基于 JSON 文件的应用配置实现，并实现 `github.com/go-netcore/abs/configuration` 的抽象契约。模块支持按展开键逐键覆盖的配置源、嵌套键访问、provider 范围内的 Section 绑定和文件变更重载，不负责应用启动或宿主生命周期。

## 使用要求

- Go 1.21 或更高版本。
- `github.com/go-netcore/abs v1.0.9` 或兼容版本。
- `github.com/go-netcore/core v1.0.8` 或兼容版本。

## 安装

```bash
go get github.com/go-netcore/configuration@latest
```

## 快速开始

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

`appsettings.json`：

```json
{
  "logging": {
    "level": "info"
  },
  "ConnectionString": "Server=localhost;Database=app"
}
```

`root.Get("logging:level")` 读取嵌套值；在当前单文件示例中，`root.Get("logging")` 返回该 provider 的原始子 map。`root.ConnectionString()` 读取标准连接字符串键。

## 配置优先级

读取顺序从高到低为：

1. `Root.Set` 写入的运行时覆盖值。
2. `Builder.SetProperty` 写入的构建期属性。
3. 配置提供程序，按添加顺序反向查找，后添加的文件优先。

`Root.Set` 对字符串值会同时写入所有 provider；非字符串值只保存在 Root 覆盖表中。字符串传播是一次性的：后续 provider 重载可能把该键恢复为文件值，但 `Root` 覆盖层仍优先于 provider。

多配置源按展开后的完整键逐键覆盖，不做父 map 的递归深合并。例如前一个源提供 `server:host`、后一个源提供 `server:port` 时，两个子键都能读取，但 `root.Get("server")` 只返回拥有 `server` 键的最后一个 provider 的原始子 map。`Section` 属于具体 provider，不会跨 provider 合并。

## 外部配置文件规则

- JSON 字面键允许包含 `:`，但使用这种字面键时必须避免与其它字面键或嵌套路径展开后的完整键冲突；例如 `{"a":{"b":1},"a:b":2}` 中嵌套路径和字面键都会得到 `a:b`，最终值取决于 map 遍历顺序，可能被任意一方覆盖。

## 主要能力

- `AddJsonFile(path, optional, reloadOnChange)` 加载 JSON 文件。
- `AddJsonFileByFactory` 在构建时配置内置 JSON 文件源，例如设置路径或 `FileProvider`；通过 `FileProvider()` 设置的 provider 会在 `Build` 时保留，并负责提供文件内容和变更令牌。JSON 解码、快照替换及错误上报由配置源和 Builder 统一处理，未设置 provider 时默认使用磁盘文件源。需要完全自定义的配置源请使用 `Add`。
- `Add(source)` 注册外部 `IConfigurationSource`。自定义 source 可在 `Build` 中创建并加载自己的 `IConfigurationProvider`（例如 YAML 等自定义文件格式），并与内置源共享添加顺序、配置优先级、文件监听、重载和错误处理流程；文件型外部源可嵌入 `github.com/go-netcore/abs/configuration.FileSource` 复用默认文件读取与监听能力。
- `ReloadDelay` 设置文件状态轮询周期，默认 5 秒，只允许在 `Created` 状态设置；它表示每隔多久检查一次文件，不是变更后的防抖延迟。
- `SetFileLoadExceptionHandler` 统一接收文件加载和重载错误；必须在 `Created` 状态设置，进入 `Building` 或之后调用会 panic。
- `Provider(name)` 按 provider 的 `Name()` 查找；内置 JSON provider 的名称是配置源 `Path()` 的原值，而不是自动截取的 basename。例如 `AddJsonFile("configs/app.json", ...)` 后应使用 `root.Provider("configs/app.json")`。`Root` 本身不提供 `GetSection`；通过 `root.Provider(name).GetSection("section").Bind(&cfg)` 可完成 provider 范围内的嵌套节点访问和对象绑定。
- `Close` 停止共享文件监听器和重载 worker；每个 `Builder` 只能成功 `Build` 一次，关闭后不可再次 `Build`。
- `Builder.Build()` 返回的 `Root` 实现 `core.IDisposable`；断言后调用 `Dispose()` 会幂等停止该 Builder 的共享 watcher 和重载 worker。直接构造、未绑定 Builder 的 `Root` 调用 `Dispose()` 为无操作。

## 重载与错误处理

- `optional=false` 的必需文件首次加载失败会 panic，并把 `Builder` 置为不可重试的失败终态；`optional=true` 的缺失文件允许启动。
- 首次加载失败会在 `Build` 释放构建锁后同步触发错误处理器；重载失败由独立串行 worker 异步记录并保留最后一次成功加载的配置快照。
- source 自带的错误处理器优先于 builder 级处理器。
- 文件监听采用轮询，只比较修改时间和文件大小；极短间隔内同大小改写可能无法识别。
- watcher 回调只做非阻塞入队，不执行加载或用户处理器；单个重载处理器 panic 不会终止后续重载。
- `reloadOnChange=true` 的 source 会在首次加载前建立监听基线并注册回调；加载期间或回调注册前发生的变更会在 `Build` 完成后触发一次合并重载，共享 `FileWatcher` 也在全部监听注册完成后才启动。若文件在首次加载期间已更新为新内容，可能会再执行一次重载，但不会丢失变更。
- 自定义 `FileProvider` 负责提供文件内容和变更令牌；加载、JSON 解码及错误上报仍由配置源和 Builder 统一处理。其变更令牌必须在变化时调用已注册回调；Builder 只在注册回调时检查一次 `HasChange()`，用于补检已经发生的变更。仅在 `Build` 内才设置 provider 的第三方 source 会退回“Build 后登记监听”的兼容路径。

## 并发与生命周期

`Builder` 的构建、属性和监听状态由内部锁保护；`Properties()` 返回快照，并发写入应使用 `SetProperty`。`Root` 的 `Get`、`Set`、`Provider` 和 `Providers` 可并发调用（自定义 provider 需自行保证线程安全）；`Root.Reload` 将 provider 放入与文件重载相同的串行 worker，调用返回不代表加载已经完成。`Close` 与 `Build` 的状态切换和运行时清理串行执行；`Build` 在释放构建锁后才同步执行首次加载错误处理器，因此处理器内可以调用 `Close`。`Root.Dispose()` 通过 `core.IDisposable` 提供相同的关闭能力，可重复调用；Builder 关闭或 Root 释放后，`Root.Reload()` 会丢弃请求并记录警告，不再同步加载配置。同步回退仅用于未绑定 Builder 的独立 `Root`。

`Builder` 的生命周期状态包括 `Created`、`Building`、`Built`、`Failed` 和 `Closed`；正常构建路径是 `Created -> Building -> Built` 或 `Created -> Building -> Failed`，`Created` 和 `Built` 可直接进入 `Closed`，`Failed` 是终态，调用 `Close` 只清理运行时并保持 `Failed`。每个实例只允许成功 `Build` 一次；`Built`、`Failed` 或 `Closed` 状态下再次 `Build` 都会 panic。首次必需源加载失败会立即停止 watcher 和重载 worker，并将实例标记为 `Failed`。`Close` 可重复调用，但不会把 `Failed` 恢复为可构建状态，也不会等待正在执行的用户错误处理器；关闭时仍在内部待处理队列中的重载会被丢弃并在日志中记录数量，worker 已取出但尚未执行的任务会记录通用的停止警告。

`Builder` 仅在 `Created` 状态允许修改。`Build` 将状态切换为 `Building` 时即冻结 Builder 自身的配置入口，此后调用 `SetProperty`、`Add`、`AddJsonFile`、`AddJsonFileByFactory`、`SetBasePath`、`ReloadDelay().Set` 或 `SetFileLoadExceptionHandler` 都会 panic；只读查询方法和 `Close` 仍可调用。该冻结不覆盖 `Sources()` 返回的 source 对象；其 `Path`、`BasePath`、`FileProvider`、`OnLoadError` 等属性仍可修改并会影响后续重载，因此 Build 后不应再修改它们。

调用方应把配置值视为只读快照。`Root` 和 `Builder` 读写属性与覆盖值时会复制嵌套 map、slice、array 及值类型结构体的可导出字段；内置 JSON provider 返回的 map、slice 和 array 也会复制。`Root` 不会再次复制自定义 `IConfigurationProvider` 的返回值，因此自定义 provider 必须自行保证快照和并发安全。指针、channel、函数等引用类型不会递归复制，应保持不可变。不应依赖配置对象的身份或跨 reload 保持同一对象。

## 当前限制

- JSON 配置未设置文件大小上限。同一 JSON 对象中的重复字面键保持标准库“后者覆盖”语义；但不同配置路径展开后的完整键碰撞（例如嵌套 `a` 的 `b` 与字面键 `a:b` 都得到 `a:b`）不在该保证内。
- `IConfigurationRoot` 接口本身不声明 `Close`；只持有该接口时可通过 `core.IDisposable` 断言调用 `Dispose()`，`Builder.Close` 仍是显式关闭入口。
- `ReloadDelay` 只能在 `Created` 状态设置；进入 `Building` 或之后调用 setter 会 panic。

## 文档

- [API 参考](https://pkg.go.dev/github.com/go-netcore/configuration)
- [指南](https://doc.go-netcore.net/cn/configuration)
- [源码仓库](https://github.com/go-netcore/configuration)

## 许可证

本项目使用 [Apache License 2.0](LICENSE)。

# GO-NETCORE JSON 配置实现

[![Go Reference](https://pkg.go.dev/badge/github.com/go-netcore/configuration.svg)](https://pkg.go.dev/github.com/go-netcore/configuration)
[![Go 1.21+](https://img.shields.io/badge/Go-1.21%2B-00ADD8?logo=go&style=flat-square)](https://go.dev/dl/)
[![Apache-2.0 License](https://img.shields.io/badge/license-Apache--2.0-blue.svg?style=flat-square)](LICENSE)
[![Latest Tag](https://img.shields.io/github/v/tag/go-netcore/configuration.svg?style=flat-square)](https://github.com/go-netcore/configuration/tags)

<div align="left">

中文 | [English](README_EN.md)

</div>

`configuration` 提供基于 JSON 文件的应用配置实现，并实现 `github.com/go-netcore/abs/configuration` 的抽象契约。模块支持有序配置源覆盖、嵌套键访问、Section 绑定和文件变更重载，不负责应用启动或宿主生命周期。

## 使用要求

- Go 1.21 或更高版本。
- `github.com/go-netcore/abs v1.0.4` 或兼容版本。
- `github.com/go-netcore/core v1.0.4` 或兼容版本。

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

`root.Get("logging:level")` 读取嵌套值；`root.Get("logging")` 返回对应的 map。`root.ConnectionString()` 读取标准连接字符串键。

## 配置优先级

读取顺序从高到低为：

1. `Root.Set` 写入的运行时覆盖值。
2. `Builder.SetProperty` 写入的构建期属性。
3. 配置提供程序，按添加顺序反向查找，后添加的文件优先。

`Root.Set` 对字符串值会同时写入所有 provider；非字符串值只保存在 Root 覆盖表中。

## 主要能力

- `AddJsonFile(path, optional, reloadOnChange)` 加载 JSON 文件。
- `AddJsonFileByFactory` 在构建时配置自定义文件源。
- `ReloadDelay` 设置文件状态轮询周期，默认 5 秒；它表示每隔多久检查一次文件，不是变更后的防抖延迟。
- `SetFileLoadExceptionHandler` 统一接收文件加载和重载错误。
- `Provider(name)` 按配置文件名取得 provider，`GetSection` 支持嵌套节点和对象绑定。
- `Close` 停止共享文件监听器和重载 worker；每个 `Builder` 只能成功 `Build` 一次，关闭后不可再次 `Build`。

## 重载与错误处理

- `optional=false` 的必需文件首次加载失败会 panic，并把 `Builder` 置为不可重试的失败终态；`optional=true` 的缺失文件允许启动。
- 首次加载失败会在 `Build` 释放构建锁后同步触发错误处理器；重载失败由独立串行 worker 异步记录并保留最后一次成功加载的配置快照。
- source 自带的错误处理器优先于 builder 级处理器。
- 文件监听采用轮询，只比较修改时间和文件大小；极短间隔内同大小改写可能无法识别。
- watcher 回调只做非阻塞入队，不执行加载或用户处理器；单个重载处理器 panic 不会终止后续重载。

## 并发与生命周期

`Builder` 的构建、属性和监听状态由内部锁保护；`Properties()` 返回快照，并发写入应使用 `SetProperty`。`Root` 的 `Get`、`Set`、`Provider` 和 `Providers` 可并发调用；`Root.Reload` 将 provider 放入与文件重载相同的串行 worker，调用返回不代表加载已经完成。`Close` 与 `Build` 串行执行。

`Builder` 的生命周期是 `Created -> Building -> Built/Failed -> Closed`。每个实例只允许成功 `Build` 一次；`Built`、`Failed` 或 `Closed` 状态下再次 `Build` 都会 panic。首次必需源加载失败会立即停止 watcher 和重载 worker，并将实例标记为 `Failed`。`Close` 可重复调用，但不会把 `Failed` 恢复为可构建状态，也不会等待正在执行的用户错误处理器；关闭期间尚未处理的重载会被丢弃并记录数量。

调用方应把配置值视为只读快照。provider 返回的嵌套 map 和 slice 已经复制，不应依赖其身份或跨 reload 保持同一对象。

## 当前限制

- JSON 配置未设置文件大小上限，重复键保持标准库“后者覆盖”语义。
- `IConfigurationRoot` 没有独立 `Close` 契约，文件监听器通过 `Builder.Close` 停止。
- `ReloadDelay` 应在 `Build` 前设置；`Build` 后修改不会改变当前 watcher 的轮询周期。

## 文档

- [API 参考](https://pkg.go.dev/github.com/go-netcore/configuration)
- [指南](https://doc.go-netcore.net/cn/configuration)
- [源码仓库](https://github.com/go-netcore/configuration)

## 许可证

本项目使用 [Apache License 2.0](LICENSE)。

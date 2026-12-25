// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package internal

// FileLoadExceptionContext 描述配置文件加载失败的错误上下文。
type FileLoadExceptionContext struct {
	_name string
	_err  error
}

// NewFileLoadExceptionContext 创建文件加载异常上下文。
func NewFileLoadExceptionContext(name string, err error) *FileLoadExceptionContext {
	return &FileLoadExceptionContext{_name: name, _err: err}
}

// Name 返回加载失败文件的路径或名称。
func (t *FileLoadExceptionContext) Name() string { return t._name }

// Error 返回文件加载失败的错误。
func (t *FileLoadExceptionContext) Error() error { return t._err }

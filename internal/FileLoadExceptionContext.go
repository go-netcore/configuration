// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

package internal

type FileLoadExceptionContext struct {
	_name string
	_err  error
}

func NewFileLoadExceptionContext(name string, err error) *FileLoadExceptionContext {
	return &FileLoadExceptionContext{_name: name, _err: err}
}

func (t *FileLoadExceptionContext) Name() string { return t._name }

func (t *FileLoadExceptionContext) Error() error { return t._err }

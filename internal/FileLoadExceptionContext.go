// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

package internal

import "github.com/go-netcore/abs/configuration"

type FileLoadExceptionContext struct {
	_provider *configuration.FileProvider
	_error    any
	_ignore   bool
}

func (t *FileLoadExceptionContext) Provider() *configuration.FileProvider { return t._provider }

func (t *FileLoadExceptionContext) Error() any { return t._error }

func (t *FileLoadExceptionContext) Ignore() bool { return t._ignore }

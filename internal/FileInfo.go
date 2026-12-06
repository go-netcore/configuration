// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

package internal

import "os"

type FileInfo struct {
	_file *os.File
	_info os.FileInfo
}

func (t *FileInfo) Ctor() {}

func (t *FileInfo) Ctor_(file *os.File, info os.FileInfo) {
	t._file = file
	t._info = info
}

func (t *FileInfo) File() *os.File {
	return t._file
}

func (t *FileInfo) FileInfo() os.FileInfo {
	return t._info
}

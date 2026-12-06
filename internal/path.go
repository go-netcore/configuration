// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

package internal

import _ "unsafe"
import "strings"

const delimiter = ":"

//go:linkname combine github.com/go-netcore/configuration.Combine
func combine(segments ...string) string { return strings.Join(segments, delimiter) }

//go:linkname getSectionKey github.com/go-netcore/configuration.GetSectionKey
func getSectionKey(path string) string {
	if len(path) == 0 {
		return path
	}
	index := strings.LastIndex(path, delimiter)
	if index == -1 {
		return path
	} else {
		return path[index+1:]
	}
}

//go:linkname getParentPath github.com/go-netcore/configuration.GetParentPath
func getParentPath(path string) string {
	if len(path) == 0 {
		return ""
	}
	index := strings.LastIndex(path, delimiter)
	if index == -1 {
		return path
	} else {
		return path[:index+1]
	}
}

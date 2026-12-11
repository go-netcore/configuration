// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

package internal

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"sync"

	"github.com/go-netcore/core"

	"github.com/go-netcore/abs/configuration"
)

type JsonConfigurationProvider struct {
	configuration.FileProvider
	_name   string
	_type   string
	_loadMu sync.Mutex
	_loaded bool
}

func (t *JsonConfigurationProvider) Ctor() {}

func (t *JsonConfigurationProvider) Ctor_(source *JsonConfigurationSource) {
	t._type = "json"
	t._name = source.Path().Get()
	t.FileProvider.Ctor(source)
}

func (t *JsonConfigurationProvider) Name() string { return t._name }
func (t *JsonConfigurationProvider) Type() string { return t._type }

const loadFailed = "load configuration file failed"

// LoadWithError reloads the provider and returns the load error to the caller.
// The provider lock is released before the error is returned, so callers may
// report it without running user code while the load lock is held.
func (t *JsonConfigurationProvider) LoadWithError() error {
	t._loadMu.Lock()
	defer t._loadMu.Unlock()

	// FileSource reports read errors through OnLoadError before returning them.
	// Suppress that path while loading; the caller owns the single error report
	// after LoadWithError releases _loadMu.
	handler := t.Source().OnLoadError().Get()
	if handler != nil {
		t.Source().OnLoadError().Set(nil)
		defer t.Source().OnLoadError().Set(handler)
	}

	err := t.load()
	if err != nil {
		return err
	}
	t._loaded = true
	return nil
}

// Load is the compatibility entry point for IConfigurationProvider. New code
// should use LoadWithError so error reporting happens outside the provider lock.
func (t *JsonConfigurationProvider) Load() {
	err := t.LoadWithError()
	if err == nil {
		return
	}
	t.reportError(err)
	if !t.Loaded() && !t.Source().Optional().Get() {
		panic(loadFailed + ": " + t._name + ": " + err.Error())
	}
	t.Logger.Error("%s: %s: %s", loadFailed, t._name, err.Error())
}

// Loaded reports whether the provider has a successful configuration snapshot.
func (t *JsonConfigurationProvider) Loaded() bool {
	t._loadMu.Lock()
	defer t._loadMu.Unlock()
	return t._loaded
}

func (t *JsonConfigurationProvider) load() error {
	file, err := t.Source().FileProvider().Get().GetFileInfo()
	if err != nil {
		return err
	}
	if file == nil || file.File() == nil {
		return errors.New("configuration file is nil")
	}
	defer file.File().Close()

	decoder := json.NewDecoder(file.File())
	var data map[string]any
	if err = decoder.Decode(&data); err != nil {
		return err
	}
	if data == nil {
		return errors.New("configuration root must be a JSON object")
	}
	var trailing any
	if err = decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return errors.New("configuration contains multiple JSON values")
		}
		return err
	}
	t.MakeMap(data)
	return nil
}

func (t *JsonConfigurationProvider) reportError(err error) {
	handler := t.Source().OnLoadError().Get()
	if handler != nil {
		path := t._name
		if !filepath.IsAbs(path) {
			path = filepath.Join(t.Source().BasePath().Get(), path)
		}
		handler.Invoke(NewFileLoadExceptionContext(path, err))
	}
}

func (t *JsonConfigurationProvider) GetSection(key string) configuration.IConfigurationSection {
	section := core.New[*configuration.Section](t, key)
	return section
}

func (t *JsonConfigurationProvider) Bind(o any) {
	if o == nil {
		t.Logger.Error("bind configuration %s failed: target cannot be nil", t._name)
		return
	}
	bytes, err := json.Marshal(t.Data().Get())
	if err != nil {
		t.Logger.Error("bind configuration %s failed: %s", t._name, err.Error())
		return
	}
	if err = json.Unmarshal(bytes, o); err != nil {
		t.Logger.Error("bind configuration %s failed: %s", t._name, err.Error())
	}
}

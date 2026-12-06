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

func (t *JsonConfigurationProvider) Load() {
	t._loadMu.Lock()
	defer t._loadMu.Unlock()

	err, fileReported := t.load()
	if err == nil {
		t._loaded = true
		return
	}
	if !fileReported {
		t.reportError(err)
	}
	if !t._loaded && !t.Source().Optional().Get() {
		panic(loadFailed + ": " + t._name + ": " + err.Error())
	}
	t.Logger.Error("%s: %s: %s", loadFailed, t._name, err.Error())
}

func (t *JsonConfigurationProvider) load() (error, bool) {
	file, err := t.Source().FileProvider().Get().GetFileInfo()
	if err != nil {
		return err, true
	}
	if file == nil || file.File() == nil {
		return errors.New("configuration file is nil"), false
	}
	defer file.File().Close()

	decoder := json.NewDecoder(file.File())
	var data map[string]any
	if err = decoder.Decode(&data); err != nil {
		return err, false
	}
	if data == nil {
		return errors.New("configuration root must be a JSON object"), false
	}
	var trailing any
	if err = decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return errors.New("configuration contains multiple JSON values"), false
		}
		return err, false
	}
	t.MakeMap(data)
	return nil, false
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

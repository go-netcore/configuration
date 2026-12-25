// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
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

// JsonConfigurationProvider 保存从 JSON 文件加载的配置快照。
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

// Name 返回作为提供程序名称的配置文件路径。
func (t *JsonConfigurationProvider) Name() string { return t._name }

// Type 返回提供程序类型。
func (t *JsonConfigurationProvider) Type() string { return t._type }

// loadFailed 是 JSON 配置加载失败时使用的错误前缀。
const loadFailed = "load configuration file failed"

// LoadWithError 重新加载提供程序并向调用方返回加载错误。
// 返回错误前会释放提供程序加载锁，调用方可以在不持有该锁的情况下执行错误上报。
func (t *JsonConfigurationProvider) LoadWithError() error {
	t._loadMu.Lock()
	defer t._loadMu.Unlock()

	// FileSource 会在返回读取错误前通过 OnLoadError 上报。
	// 加载期间暂时屏蔽该路径；调用方负责在 LoadWithError 释放 _loadMu
	// 之后统一上报一次错误。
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

// Load 是 IConfigurationProvider 的兼容入口。新代码应使用 LoadWithError，
// 以便在提供程序锁外执行错误上报。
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

// Loaded 表示提供程序是否已经成功加载过配置快照。
func (t *JsonConfigurationProvider) Loaded() bool {
	t._loadMu.Lock()
	defer t._loadMu.Unlock()
	return t._loaded
}

// load 读取 JSON 文件并将其转换为 provider 的配置快照。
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

// reportError 在加载锁外通知配置源错误处理器。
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

// GetSection 返回以当前提供程序为根的配置节。
func (t *JsonConfigurationProvider) GetSection(key string) configuration.IConfigurationSection {
	section := core.New[*configuration.Section](t, key)
	return section
}

// Bind 将当前提供程序中的配置解码到目标对象。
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

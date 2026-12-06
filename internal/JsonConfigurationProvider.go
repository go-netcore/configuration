// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

package internal

import "encoding/json"
import (
	"github.com/go-netcore/abs/configuration"
	"github.com/go-netcore/core"
	"github.com/go-netcore/logging"
)

type JsonConfigurationProvider struct {
	configuration.FileProvider
	_name string
	_type string
}

func (t *JsonConfigurationProvider) Ctor() {}

func (t *JsonConfigurationProvider) Ctor_(source *JsonConfigurationSource) {
	t._type = "json"
	t.FileProvider.Ctor(source)
}

func (t *JsonConfigurationProvider) Name() string { return t._name }
func (t *JsonConfigurationProvider) Type() string { return t._type }

const __load_failed = "load configuration file failed"

func (t *JsonConfigurationProvider) Load() {
	name := t.Source().Path().Get()
	file, err := t.Source().FileProvider().Get().GetFileInfo()
	defer file.File().Close()
	var data map[string]any
	if err != nil { goto ERROR_LOAD }
	err = json.NewDecoder(file.File()).Decode(&data)
	if err != nil { goto ERROR_LOAD }
	t._name = name
	t.MakeMap(data)
	return
ERROR_LOAD:
	if t.Source().Optional().Get() {
		t.Logger.Log(logging.ERROR, "[1;40;31m%s: %s%c[0m", 0x1b, __load_failed, err.Error(), 0x1b)
	} else {
		panic(__load_failed + ": " + err.Error())
	}
}

func (t *JsonConfigurationProvider) GetSection(key string) configuration.IConfigurationSection {
	return core.New[*configuration.Section](t, key)
}

func (t *JsonConfigurationProvider) Bind(o any) {
	bs, err := json.Marshal(t.Data().Get())
	if err != nil { goto ERROR_BIND }
	err = json.Unmarshal(bs, o)
	if err != nil { goto ERROR_BIND }
	return
ERROR_BIND:
	t.Logger.Error("bind section value error: %s", err.Error())
}

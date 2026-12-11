// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

package internal

import (
	"github.com/go-netcore/abs/configuration"
	"github.com/go-netcore/core"
)

type JsonConfigurationSource struct {
	configuration.FileSource
}

func (t *JsonConfigurationSource) Ctor() {}

func (t *JsonConfigurationSource) Ctor_(basePath string) {
	t.Ctor()
	t.FileSource.BasePath().Set(basePath)
}

func (t *JsonConfigurationSource) Ctor__(basePath string, optional, reload bool) {
	t.Ctor_(basePath)
	t.Optional().Set(optional)
	t.ReloadOnChange().Set(reload)
}

func (t *JsonConfigurationSource) Build(builder configuration.IConfigurationBuilder) configuration.IConfigurationProvider {
	if builder == nil {
		panic("configuration builder cannot be nil")
	}
	t.FileProvider().Set(t)
	t.EnsureDefaults(builder)
	provider := core.New[*JsonConfigurationProvider](t)
	if err := provider.LoadWithError(); err != nil {
		fatal := !t.Optional().Get() && !provider.Loaded()
		if receiver, ok := builder.(interface {
			RegisterInitialLoadError(configuration.IConfigurationSource, error, bool)
		}); ok {
			receiver.RegisterInitialLoadError(t, err, fatal)
			return provider
		}

		provider.reportError(err)
		if fatal {
			panic(loadFailed + ": " + t.Path().Get() + ": " + err.Error())
		}
		provider.Logger.Error("%s: %s: %s", loadFailed, t.Path().Get(), err.Error())
	}
	return provider
}

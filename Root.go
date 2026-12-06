// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

package configuration

import "github.com/go-netcore/abs/configuration"

type Root struct {
	_kv        map[string]any
	_providers map[string]configuration.IConfigurationProvider
}

func (t *Root) Ctor() {}

func (t *Root) Ctor_(providers []configuration.IConfigurationProvider, properties map[string]any) {
	t._kv = properties
	t._providers = make(map[string]configuration.IConfigurationProvider)
	if providers == nil {
		panic("argument is null")
	}
	for _, provider := range providers {
		if provider.Name() != "" {
			t._providers[provider.Name()] = provider
		}
	}
}

func (t *Root) Get(key string) any { return t._kv[key] }

func (t *Root) Set(key string, value any) { t._kv[key] = value }

func (t *Root) Provider(name string) configuration.IConfigurationProvider {
	return t._providers[name]
}

func (t *Root) Providers() map[string]configuration.IConfigurationProvider {
	return t._providers
}

func (t *Root) ConnectionString() string {
	for _, v := range t._providers {
		r := v.GetSection("ConnectionString")
		if r != nil {
			return r.Value()
		}
	}
	return ""
}

func (t *Root) Reload() {
	for _, provider := range t._providers {
		provider.Load()
	}
}

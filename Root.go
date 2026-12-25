// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package configuration

import (
	"fmt"
	"sync"

	"github.com/go-netcore/abs/configuration"
	"github.com/go-netcore/configuration/internal"
	"github.com/go-netcore/core"
)

// Root is the default configuration root with layered provider lookup.
type Root struct {
	_locker      sync.RWMutex
	_values      map[string]any
	_overrides   map[string]any
	_providers   []configuration.IConfigurationProvider
	_providerMap map[string]configuration.IConfigurationProvider
	_reload      func(configuration.IConfigurationProvider)
	_dispose     func()
	_disposeOnce sync.Once
}

// 编译期确认 Root 实现了 core.IDisposable。
var _ core.IDisposable = (*Root)(nil)

func (t *Root) Ctor() {
	t._values = make(map[string]any)
	t._overrides = make(map[string]any)
	t._providers = make([]configuration.IConfigurationProvider, 0)
	t._providerMap = make(map[string]configuration.IConfigurationProvider)
}

func (t *Root) Ctor_(providers []configuration.IConfigurationProvider, properties map[string]any) {
	t.Ctor()
	if providers == nil {
		panic("configuration providers cannot be nil")
	}
	t._providers = append(t._providers, providers...)
	for _, provider := range providers {
		if provider == nil {
			panic("configuration provider cannot be nil")
		}
		if provider.Name() != "" {
			t._providerMap[provider.Name()] = provider
		}
	}
	for key, value := range properties {
		if key == watcherProperty {
			continue
		}
		t._values[key] = internal.SnapshotValue(value)
	}
}

// Get returns the effective value for key, checking overrides, builder
// properties, and providers in reverse registration order.
func (t *Root) Get(key string) any {
	t._locker.RLock()
	if value, ok := t._overrides[key]; ok {
		snapshot := internal.SnapshotValue(value)
		t._locker.RUnlock()
		return snapshot
	}
	value, ok := t._values[key]
	providers := t._providers
	t._locker.RUnlock()
	if ok {
		return internal.SnapshotValue(value)
	}

	for index := len(providers) - 1; index >= 0; index-- {
		if providerValue, exists := providers[index].TryGet(key); exists {
			return providerValue
		}
	}
	return nil
}

// Set stores a runtime override and propagates string values to all providers.
func (t *Root) Set(key string, value any) {
	snapshot := internal.SnapshotValue(value)
	t._locker.Lock()
	defer t._locker.Unlock()
	if text, ok := snapshot.(string); ok {
		for _, provider := range t._providers {
			provider.Set(key, text)
		}
	}
	t._overrides[key] = snapshot
}

// Provider returns the named configuration provider, or nil when it is absent.
func (t *Root) Provider(name string) configuration.IConfigurationProvider {
	t._locker.RLock()
	defer t._locker.RUnlock()
	return t._providerMap[name]
}

// Providers returns a snapshot map of all named configuration providers.
func (t *Root) Providers() map[string]configuration.IConfigurationProvider {
	t._locker.RLock()
	defer t._locker.RUnlock()
	providers := make(map[string]configuration.IConfigurationProvider, len(t._providerMap))
	for name, provider := range t._providerMap {
		providers[name] = provider
	}
	return providers
}

// ConnectionString returns the value of the ConnectionString key as a string.
func (t *Root) ConnectionString() string {
	value := t.Get("ConnectionString")
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

// Reload enqueues every provider on the Builder-owned serial reload worker.
// Reload returns after enqueueing; callers must observe configuration values or
// their own readiness signal to know that reloads have completed. Reload
// requests made after the owning Builder is closed are ignored. A Root built
// without a Builder falls back to synchronous provider.Load calls.
func (t *Root) Reload() {
	t._locker.RLock()
	providers := append([]configuration.IConfigurationProvider(nil), t._providers...)
	reload := t._reload
	t._locker.RUnlock()
	for _, provider := range providers {
		if reload != nil {
			reload(provider)
			continue
		}
		provider.Load()
	}
}

// Dispose stops the watcher and reload worker owned by the Builder that
// created this Root. It is idempotent and is a no-op for a Root constructed
// directly without a Builder.
func (t *Root) Dispose() {
	t._disposeOnce.Do(func() {
		if t._dispose != nil {
			t._dispose()
		}
	})
}

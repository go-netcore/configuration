// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

package configuration

import (
	"os"
	"time"
)
import (
	"github.com/go-netcore/abs/configuration"
	"github.com/go-netcore/configuration/internal"
	"github.com/go-netcore/core"
	"github.com/go-netcore/core/IO"
)

var event core.A0

// Builder is implementation of IConfigurationBuilder.
type Builder struct {
	_basePath		string
	_sources		[]configuration.IConfigurationSource
	_properties		map[string]any
	_reloadDelay	time.Duration
	_factories		core.EVENT_A0
}

func (t *Builder) Ctor() {
	t._sources = []configuration.IConfigurationSource{}
	t._properties = map[string]any{ "__watcher":  core.New[*IO.FileWatcher]()}
	t._basePath, _ = os.Getwd()
	t._factories = event.Add(func() {})
	t._reloadDelay = time.Second * 5
}
func (t *Builder) ReloadDelay() core.Property[time.Duration] {
	return core.PropertyFactory(func() time.Duration { return t._reloadDelay }, func(i time.Duration) { t._reloadDelay = i })
}

// Properties configure properties
func (t *Builder) Properties() map[string]any { return t._properties }
// Sources retrieve all configuration sources of the current builder
func (t *Builder) Sources() []configuration.IConfigurationSource { return t._sources }
// Add configuration source to the current builder
func (t *Builder) Add(source configuration.IConfigurationSource) configuration.IConfigurationBuilder {
	if source == nil {
		panic("argument is nil")
	}
	if source.BasePath().Get() == "" {
		source.BasePath().Set(t._basePath)
	}
	t._sources = append(t._sources, source)
	return t
}
// AddJsonFile load the byte stream of the JSON format file into memory
// and parse it into key value pairs.
func (t *Builder) AddJsonFile(path string, optional, reloadOnChange bool) IConfigurationBuilder {
	t.AddJsonFileByFactory(func(j configuration.IConfigurationSource) {
		p := path
		j.Path().Set(p)
	}, optional, reloadOnChange)
	return t
}
// AddJsonFileByFactory load the byte stream of the JSON format file by delegation
// into memory and parse it into key value pairs.
func (t *Builder) AddJsonFileByFactory(action func(source configuration.IConfigurationSource), optional, reloadOnChange bool) IConfigurationBuilder {
	t._factories = t._factories.Add(func() {
		source := core.New[*internal.JsonConfigurationSource](t._basePath, optional, reloadOnChange)
		action(source)
		t.Add(source)
	})
	return t
}
// SetBasePath set the root path of the configuration file
func (t *Builder) SetBasePath(path string) configuration.IConfigurationBuilder {
	t._basePath = path
	return t
}
// SetFileLoadExceptionHandler set a handler for handling file read exceptions
func (t *Builder) SetFileLoadExceptionHandler(handler core.A1[configuration.IFileLoadExceptionContext]) {
	t._properties["__file_load_exception_handler"] = handler
}
// GetFileLoadExceptionHandler get a handler for handling file read exceptions
func (t *Builder) GetFileLoadExceptionHandler() core.A1[configuration.IFileLoadExceptionContext] {
	if handler, ok := t._properties["__file_load_exception_handler"]; ok {
		return handler.(core.A1[configuration.IFileLoadExceptionContext])
	}
	return nil
}
// Build configurator root instance
func (t *Builder) Build() configuration.IConfigurationRoot {
	t._properties["__watcher"].(*IO.FileWatcher).Start(t._reloadDelay)
	providers := make([]configuration.IConfigurationProvider, 0)
	t._factories.Invoke()
	for _, source := range t._sources {
		p := source.Build(t)
		if source.ReloadOnChange().Get() {
			source.FileProvider().Get().Watch().RegisterChangeCallback(func(states []any) {
				p.Load()
			})
		}
		providers = append(providers, p)
	}
	return core.New[*Root](providers, t._properties)
}

func (t *Builder) Get() []configuration.IConfigurationSource {
	return t._sources
}

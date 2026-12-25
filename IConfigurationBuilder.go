// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package configuration

import "github.com/go-netcore/abs/configuration"

// IConfigurationBuilder extends the abs.configuration.IConfigurationBuilder
// contract with JSON file source helpers.
type IConfigurationBuilder interface {
	configuration.IConfigurationBuilder
	// AddJsonFile adds a JSON file source. The file is loaded during Build.
	// optional controls whether a first-load failure is fatal, and
	// reloadOnChange controls whether the file is watched and reloaded.
	AddJsonFile(path string, optional, reloadOnChange bool) IConfigurationBuilder
	// AddJsonFileByFactory adds a deferred JSON file source. action runs during
	// Build and may configure the source's path, file provider, or error handler.
	// optional and reloadOnChange have the same meaning as in AddJsonFile.
	AddJsonFileByFactory(action func(source configuration.IConfigurationSource), optional, reloadOnChange bool) IConfigurationBuilder
}

// IConfiguration aliases the configuration contract from abs/configuration.
type IConfiguration = configuration.IConfiguration

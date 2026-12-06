// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

package configuration

import "github.com/go-netcore/abs/configuration"

// IConfigurationBuilder extends the abs.configuration.IConfigurationBuilder,
// added support for files.
type IConfigurationBuilder interface {
	configuration.IConfigurationBuilder
	// AddJsonFile load the byte stream of the JSON format file into memory
	// and parse it into key value pairs.
	AddJsonFile(path string, optional, reloadOnChange bool) IConfigurationBuilder
	// AddJsonFileByFactory load the byte stream of the JSON format file by delegation
	// into memory and parse it into key value pairs.
	AddJsonFileByFactory(action func(source configuration.IConfigurationSource), optional, reloadOnChange bool) IConfigurationBuilder
}

type IConfiguration = configuration.IConfiguration

// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by Apache-style license that can
// be found in the LICENSE file.

// Package configuration provides an implementation of configuration extension.
//
// The package is an implementation of configuration extension. The configuration
// file format supports JSON and support memory-based configuration.
//
// # How to build
//
// The IConfigurationBuilder expands abstract interface
// github.com/go-netcore/abs/configuration/IConfigurationBuilder
// to support JSON file.
//
// The Builder struct is a default implementation of the IConfigurationBuilder
// interface, used to build the instance of the IConfiguration interface.
//
//		builder := core.New[*Builder]()
//
//		builder.AddJsonFile("your_setting.json", false, false)
//
//		var cfg IConfiguration = config.Build()
//
//		var provider IConfigurationProvider = cfg.Provider("your_setting.json")
//
//		if value, ok := TryGet("your_key"); ok {
//		    fmt.println(v)
//		}
//
// # Core Object
//
// IConfigurationBuilder,
// Builder,
// IConfiguration,
// Root
package configuration
// @ Create by 18lii 2023-1-19

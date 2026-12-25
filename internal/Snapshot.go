// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package internal

import "reflect"

// SnapshotValue 返回嵌套 map、slice、array、interface 及值类型结构体导出字段的深拷贝。
func SnapshotValue(value any) any {
	if value == nil {
		return nil
	}
	return snapshotReflectValue(reflect.ValueOf(value)).Interface()
}

// snapshotReflectValue 递归复制反射值中的容器和值类型结构体可导出字段。
func snapshotReflectValue(value reflect.Value) reflect.Value {
	if !value.IsValid() {
		return value
	}
	switch value.Kind() {
	case reflect.Interface:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		cloned := SnapshotValue(value.Elem().Interface())
		if cloned == nil {
			return reflect.Zero(value.Type())
		}
		return reflect.ValueOf(cloned)
	case reflect.Map:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		result := reflect.MakeMapWithSize(value.Type(), value.Len())
		iter := value.MapRange()
		for iter.Next() {
			result.SetMapIndex(iter.Key(), snapshotReflectValue(iter.Value()))
		}
		return result
	case reflect.Slice:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		result := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for index := 0; index < value.Len(); index++ {
			result.Index(index).Set(snapshotReflectValue(value.Index(index)))
		}
		return result
	case reflect.Array:
		result := reflect.New(value.Type()).Elem()
		for index := 0; index < value.Len(); index++ {
			result.Index(index).Set(snapshotReflectValue(value.Index(index)))
		}
		return result
	case reflect.Struct:
		result := reflect.New(value.Type()).Elem()
		result.Set(value)
		for index := 0; index < value.NumField(); index++ {
			source := value.Field(index)
			target := result.Field(index)
			if !source.CanInterface() || !target.CanSet() {
				continue
			}
			cloned := SnapshotValue(source.Interface())
			if cloned == nil {
				target.Set(reflect.Zero(target.Type()))
				continue
			}
			clonedValue := reflect.ValueOf(cloned)
			if clonedValue.Type().AssignableTo(target.Type()) {
				target.Set(clonedValue)
			}
		}
		return result
	default:
		return value
	}
}

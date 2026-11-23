// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"strconv"
	"strings"
)

func valueAtPath(document map[string]any, path string) (any, bool) {
	var current any = document
	for part := range strings.SplitSeq(path, ".") {
		switch value := current.(type) {
		case map[string]any:
			var ok bool
			current, ok = value[part]
			if !ok {
				return nil, false
			}
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(value) {
				return nil, false
			}
			current = value[index]
		default:
			return nil, false
		}
	}
	return current, true
}

func setValueAtPath(document map[string]any, path string, value any) {
	setPathValue(document, strings.Split(path, "."), value)
}

func setPathValue(current any, parts []string, value any) any {
	if len(parts) == 0 {
		return value
	}
	switch object := current.(type) {
	case map[string]any:
		next := object[parts[0]]
		if next == nil && len(parts) > 1 {
			next = make(map[string]any)
		}
		object[parts[0]] = setPathValue(next, parts[1:], value)
		return object
	case []any:
		index, err := strconv.Atoi(parts[0])
		if err != nil || index < 0 || index >= len(object) {
			return object
		}
		object[index] = setPathValue(object[index], parts[1:], value)
		return object
	default:
		if _, err := strconv.Atoi(parts[0]); err == nil {
			return current
		}
		created := make(map[string]any)
		created[parts[0]] = setPathValue(nil, parts[1:], value)
		return created
	}
}

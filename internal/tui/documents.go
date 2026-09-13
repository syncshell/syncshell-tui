// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func restoreSecrets(document, baseline json.RawMessage) (json.RawMessage, error) {
	if !json.Valid(document) {
		return nil, errors.New("configuration must be valid JSON")
	}
	return transformSecrets(document, baseline)
}

func transformSecrets(document, baseline json.RawMessage) (json.RawMessage, error) {
	var value any
	if err := json.Unmarshal(document, &value); err != nil {
		return nil, err
	}
	var original any
	if len(baseline) > 0 {
		if err := json.Unmarshal(baseline, &original); err != nil {
			return nil, err
		}
	}
	transformSecretValue(value, original, len(baseline) > 0)
	return json.Marshal(value)
}

func transformSecretValue(value, original any, restoring bool) {
	switch current := value.(type) {
	case map[string]any:
		baseline, _ := original.(map[string]any)
		for key, child := range current {
			originalChild := baseline[key]
			if secretKey(key) {
				text, ok := child.(string)
				if restoring && ok && text == secretPlaceholder {
					current[key] = originalChild
				} else if !restoring && ok && text != "" {
					current[key] = secretPlaceholder
				}
				continue
			}
			transformSecretValue(child, originalChild, restoring)
		}
	case []any:
		baseline, _ := original.([]any)
		for index, child := range current {
			var originalChild any
			if restoring {
				originalChild = matchingArrayValue(child, baseline)
			} else if index < len(baseline) {
				originalChild = baseline[index]
			}
			transformSecretValue(child, originalChild, restoring)
		}
	}
}

func matchingArrayValue(value any, baseline []any) any {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	for _, key := range []string{"deviceID", "id"} {
		identity, ok := object[key]
		if !ok {
			continue
		}
		for _, candidate := range baseline {
			original, _ := candidate.(map[string]any)
			if original[key] == identity {
				return candidate
			}
		}
	}
	return nil
}

func secretKey(key string) bool {
	normalized := strings.ToLower(key)
	return strings.Contains(normalized, "password") || normalized == "apikey" ||
		strings.Contains(normalized, "token")
}

func setJSONIdentity(document json.RawMessage, key, value string) (json.RawMessage, error) {
	var object map[string]any
	if err := json.Unmarshal(document, &object); err != nil {
		return nil, err
	}
	object[key] = value
	return json.Marshal(object)
}

func jsonString(document json.RawMessage, key string) (string, error) {
	var object map[string]any
	if err := json.Unmarshal(document, &object); err != nil {
		return "", errors.New("configuration must be a JSON object")
	}
	value, ok := object[key].(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", key)
	}
	return value, nil
}

func sameJSON(left, right json.RawMessage) bool {
	var leftValue, rightValue any
	if json.Unmarshal(left, &leftValue) != nil || json.Unmarshal(right, &rightValue) != nil {
		return false
	}
	leftJSON, leftErr := json.Marshal(leftValue)
	rightJSON, rightErr := json.Marshal(rightValue)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

func connectionFieldsChanged(baseline, document json.RawMessage) bool {
	var before, after map[string]any
	if json.Unmarshal(baseline, &before) != nil || json.Unmarshal(document, &after) != nil {
		return true
	}
	for _, key := range []string{"address", "apiKey", "authMode", "password", "user", "useTLS"} {
		left, _ := json.Marshal(before[key])
		right, _ := json.Marshal(after[key])
		if !bytes.Equal(left, right) {
			return true
		}
	}
	return false
}

func settingsConnectionFieldsChanged(baseline, document json.RawMessage) bool {
	var before, after map[string]json.RawMessage
	if json.Unmarshal(baseline, &before) != nil || json.Unmarshal(document, &after) != nil {
		return true
	}
	return connectionFieldsChanged(before["gui"], after["gui"])
}

func appendFolderMember(folder map[string]any, deviceID string) {
	devices, _ := folder["devices"].([]any)
	for _, value := range devices {
		entry, _ := value.(map[string]any)
		if entry["deviceID"] == deviceID {
			return
		}
	}
	folder["devices"] = append(devices, map[string]any{
		"deviceID": deviceID, "encryptionPassword": "",
	})
}

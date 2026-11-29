package project

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func overrideRoleKey(key string) (group, field string, ok bool) {
	parts := strings.Split(key, ".")
	if len(parts) != 3 || parts[0] != "roles" || !slices.Contains(RoleOverrideGroups, parts[1]) {
		return "", "", false
	}
	return parts[1], parts[2], true
}

func SetPreference(projectJSON, prefsJSON []byte, key, value string) ([]byte, bool, error) {
	var s *setting
	for i := range preferenceSettings {
		if preferenceSettings[i].key == key {
			s = &preferenceSettings[i]
		}
	}
	if s == nil || key == "schema" {
		return nil, false, fmt.Errorf("%s is not a preference you can set", key)
	}
	ovGroup, ovField, isOverride := overrideRoleKey(key)
	if key == "roles.default.thinking" || isOverride {
		if trimmed := strings.TrimSpace(value); trimmed == "" || trimmed == "default" {
			return updatePreferences(projectJSON, prefsJSON, s.safety, func(raw map[string]any) {
				parts := strings.Split(key, ".")
				rolesObj, ok := raw["roles"].(map[string]any)
				if !ok {
					return
				}
				groupObj, ok := rolesObj[parts[1]].(map[string]any)
				if !ok {
					return
				}
				delete(groupObj, parts[2])
				if isOverride && len(groupObj) == 0 {
					delete(rolesObj, parts[1])
				}
			})
		}
	}
	if key == "roles.default.model" || (isOverride && ovField == "model") {
		group := "default"
		if isOverride {
			group = ovGroup
		}
		var existingPrefs []byte
		if len(strings.TrimSpace(string(prefsJSON))) > 0 {
			existingPrefs = prefsJSON
		}
		cur, _ := Parse(projectJSON, existingPrefs)
		if cur.Preferences.Roles.For(group).Harness == DefaultHarness {
			trimmed := strings.TrimSpace(value)
			if base, eff := SplitAgyModel(trimmed); eff != "" {
				return nil, false, fmt.Errorf("%s: %q combines model and effort; set %q here and set roles.%s.thinking to %q", key, trimmed, base, group, eff)
			}
		}
	}
	var v any
	switch s.kind {
	case kBool:
		b, err := strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return nil, false, fmt.Errorf("%s: must be true or false", key)
		}
		v = b
	case kInt:
		if _, err := strconv.Atoi(strings.TrimSpace(value)); err != nil {
			return nil, false, fmt.Errorf("%s: must be a whole number", key)
		}
		v = json.Number(strings.TrimSpace(value))
	case kStrings, kGlobs, kArgv:
		var list []any
		if strings.HasPrefix(strings.TrimSpace(value), "[") {
			if err := json.Unmarshal([]byte(value), &list); err != nil {
				return nil, false, fmt.Errorf("%s: %v", key, err)
			}
		} else {
			for item := range strings.SplitSeq(value, ",") {
				if item = strings.TrimSpace(item); item != "" {
					list = append(list, item)
				}
			}
		}
		if list == nil {
			list = []any{}
		}
		v = list
	default:
		v = strings.TrimSpace(value)
	}
	if problems := check(*s, v); len(problems) > 0 {
		return nil, false, fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return updatePreferences(projectJSON, prefsJSON, s.safety, func(raw map[string]any) {
		obj := raw
		parts := strings.Split(key, ".")
		for _, part := range parts[:len(parts)-1] {
			child, ok := obj[part].(map[string]any)
			if !ok {
				child = map[string]any{}
				obj[part] = child
			}
			obj = child
		}
		obj[parts[len(parts)-1]] = v
	})
}

func updatePreferences(projectJSON, prefsJSON []byte, safety bool, mutate func(map[string]any)) ([]byte, bool, error) {
	raw := map[string]any{}
	if len(strings.TrimSpace(string(prefsJSON))) > 0 {
		var err error
		if raw, err = decodeObject(prefsJSON); err != nil {
			return nil, false, err
		}
	}
	if _, ok := raw["schema"]; !ok {
		raw["schema"] = json.Number(strconv.Itoa(SchemaVersion))
	}
	mutate(raw)
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return nil, false, err
	}
	out = append(out, '\n')
	if _, problems := Parse(projectJSON, out); len(problems) > 0 {
		return nil, false, fmt.Errorf("the change leaves the config invalid: %s", strings.Join(problems, "; "))
	}
	return out, safety, nil
}

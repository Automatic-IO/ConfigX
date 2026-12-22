package config

import (
	"fmt"
	"strings"
)

func (f *field) storageChoice(value string) string {
	switch f.key() {
	case "name":
		return map[string]string{
			"direct": "Standard partitions",
			"lvm":    "Logical volumes with optional encryption",
			"zfs":    "ZFS root filesystem",
			"btrfs":  "Btrfs with root and home subvolumes",
			"hybrid": "Hardware-backed encryption options",
		}[value]
	case "sizing-policy":
		return map[string]string{"scaled": "Leave room for growth when possible", "all": "Use all remaining space for root"}[value]
	case "ptable":
		return map[string]string{"gpt": "Modern partition table", "msdos": "Legacy MBR"}[value]
	}
	return ""
}

// Only show fixed choices and counts in the form. Keep free text, disk
// identifiers and the entire YAML preview private.
func (f *field) storageStatus(v any) string {
	if f.schema.Enum != nil && f.schema.Validate(v) == nil {
		if choice, ok := v.(string); ok {
			return choice
		}
	}
	if f.typ == "boolean" {
		if b, ok := v.(bool); ok {
			if b {
				return "On"
			}
			return "Off"
		}
	}
	if items, ok := v.([]any); ok {
		return fmt.Sprintf("%d items", len(items))
	}
	if f.key() == "match" {
		if rules, ok := v.(object); ok {
			if len(rules) == 0 {
				return "! any disk"
			}
			if len(rules) == 1 {
				return "1 rule"
			}
			return fmt.Sprintf("%d rules", len(rules))
		}
	}
	if f.key() == "layout" || strings.HasSuffix(f.path, "config[]") {
		obj, _ := v.(object)
		for _, c := range f.children {
			if c.key() == "name" || c.key() == "type" {
				return c.storageStatus(obj[c.key()])
			}
		}
	}
	return "set"
}

// Keep incompatible settings visible until the user removes them.
func layoutOption(key, name string) bool {
	switch key {
	case "sizing-policy":
		return name == "lvm"
	case "password":
		return name == "lvm" || name == "btrfs"
	case "encrypted":
		return name == "hybrid"
	}
	return true
}

func storageIssues(data object) issues {
	storage, _ := data["storage"].(object)
	var list issues
	if actions, ok := storage["config"].([]any); ok {
		for i, entry := range actions {
			action, _ := entry.(object)
			for _, key := range []string{"id", "type"} {
				if v, _ := action[key].(string); strings.TrimSpace(v) == "" {
					list = append(list, issue{[]string{"storage", "config", index(i), key}, "required for a manual action"})
				}
			}
		}
	}
	layout, ok := storage["layout"].(object)
	if !ok {
		return list
	}
	add := func(key, reason string) { list = append(list, issue{[]string{"storage", "layout", key}, reason}) }
	if _, exists := storage["config"]; exists {
		list = append(list, issue{[]string{"storage", "config"}, "choose guided layout or manual actions, then remove the other with d"})
	}
	name, _ := layout["name"].(string)
	if strings.TrimSpace(name) == "" {
		add("name", "choose a layout type")
	}
	for _, key := range []string{"sizing-policy", "password", "encrypted"} {
		if _, set := layout[key]; set && !layoutOption(key, name) {
			add(key, "incompatible with layout type · change type or remove with d")
		}
	}
	return list
}

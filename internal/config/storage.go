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
			if (f.key() == "layout" && c.key() == "name") || c.key() == "type" {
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
		return name == "lvm" || name == "btrfs" || name == "zfs"
	case "recovery-key":
		return name == "lvm" || name == "btrfs"
	case "encrypted":
		return name == "hybrid"
	}
	return true
}

func storageIssues(data object) issues {
	storage, _ := data["storage"].(object)
	var list issues
	for _, k := range []string{"layout", "config"} {
		if val, set := storage[k]; set {
			_, isMap := val.(object)
			_, isList := val.([]any)
			if k == "layout" && !isMap || k == "config" && !isList {
				list = append(list, issue{[]string{"storage", k}, "expected a layout mapping or manual action list"})
			}
		}
	}
	if actions, ok := storage["config"].([]any); ok {
		list = append(list, actionIssues(actions)...)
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
	list = append(list, layoutIssues(layout)...)
	add := func(key, reason string) { list = append(list, issue{[]string{"storage", "layout", key}, reason}) }
	if _, exists := storage["config"]; exists {
		list = append(list, issue{[]string{"storage", "config"}, "choose guided layout or manual actions, then remove the other with d"})
	}
	name, _ := layout["name"].(string)
	if strings.TrimSpace(name) == "" {
		add("name", "choose a layout type")
	}
	for _, key := range []string{"sizing-policy", "password", "encrypted", "recovery-key"} {
		if _, set := layout[key]; set && !layoutOption(key, name) {
			add(key, "incompatible with layout type · change type or remove with d")
		}
	}
	return list
}

// Reuse the single-selector form for each entry in an ordered fallback list.
func orderedMatches(f *field) *field {
	list := *f
	list.typ = "array"
	list.item = f
	list.children = nil
	return &list
}

// Keep the original action order visible. Indentation expresses the dependency
// depth, while the parent label disambiguates siblings on different disks.
func (m *editor) storageLabels() map[string]string {
	if !m.section.storage || m.section.typ != "array" || m.section.key() != "config" || m.section.item == nil {
		return nil
	}
	out := map[string]string{}
	depth := map[string]int{}
	for i, entry := range m.list() {
		action, _ := m.privatePreview(m.section.item, entry).(object)
		id, _ := action["id"].(string)
		if id == "" || id == masked {
			continue
		}
		label := clean(id)
		for _, key := range []string{"device", "volume", "volgroup"} {
			if ref, ok := action[key].(string); ok && ref != masked {
				prior, found := depth[ref]
				if found {
					depth[id] = min(prior+1, 5)
					label = strings.Repeat("  ", depth[id]-1) + "└ " + label
				} else {
					label = "! " + label
				}
				label += " ← " + clean(ref)
				break
			}
		}
		if _, set := depth[id]; !set {
			depth[id] = 0
		}
		for _, key := range []string{"path", "serial", "fstype"} {
			if value, ok := action[key].(string); ok && value != masked {
				label += " · " + clean(value)
			}
		}
		out[index(i)] = label
	}
	return out
}

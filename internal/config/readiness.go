package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

func installerIssues(root *field, data object) issues {
	list := storageIssues(data)
	ssh, _ := data["ssh"].(object)
	list = append(list, keyIssues(ssh["authorized-keys"], "ssh", "authorized-keys")...)
	if id, ok := data["identity"].(object); ok {
		for _, key := range []string{"username", "hostname"} {
			if v, ok := id[key].(string); ok && (strings.ContainsAny(v, " /:\t\r\n") || strings.HasPrefix(v, "-")) {
				list = append(list, issue{[]string{"identity", key}, "invalid account or host name"})
			}
		}
	}
	list = append(list, networkIssues(data)...)
	list = append(list, deviceIssues(data)...)
	for _, key := range slices.Sorted(maps.Keys(data)) {
		if root.schema.Properties[key] == nil {
			list = append(list, issue{[]string{key}, "unknown installer property · check the name or target installer version"})
		}
	}
	interactive := profileFor(root).Interactive
	sections, _ := data["interactive-sections"].([]any)
	for i, item := range sections {
		if name, ok := item.(string); ok && name != "*" && !slices.Contains(interactive, name) {
			list = append(list, issue{[]string{"interactive-sections", index(i)}, "choose an interactive installer screen or *"})
		}
	}
	for _, key := range []string{"early-commands", "late-commands", "error-commands"} {
		items, _ := data[key].([]any)
		for i, item := range items {
			if args, ok := item.([]any); ok && len(args) == 0 {
				list = append(list, issue{[]string{key, index(i)}, "expected a program and optional arguments"})
			}
		}
	}
	return list
}

var actionInputs = map[string][]string{
	"partition": {"device"}, "format": {"volume"}, "mount": {"device"},
	"lvm_volgroup": {"devices"}, "lvm_partition": {"volgroup"}, "raid": {"devices"},
	"dm_crypt": {"volume"}, "zpool": {"vdevs"}, "zfs": {"pool"}, "bcache": {"backing_device"},
}

var actionRequired = map[string][]string{
	"partition": {"size"}, "format": {"fstype"}, "lvm_volgroup": {"name"},
	"lvm_partition": {"name"}, "raid": {"name", "raidlevel"}, "zpool": {"pool"},
	"zfs": {"volume"}, "dasd": {"device_id"},
}

func actionIssues(actions []any) issues {
	var list issues
	ids := map[string]string{}
	for i, item := range actions {
		a, _ := item.(object)
		id, _ := a["id"].(string)
		kind, _ := a["type"].(string)
		add := func(key, reason string) {
			list = append(list, issue{[]string{"storage", "config", index(i), key}, reason})
		}
		if _, exists := ids[id]; exists {
			add("id", "duplicate storage action ID")
		}
		if kind != "" && actionFields[kind] == "" {
			add("type", "unsupported manual action · check the target Curtin version")
		}
		for _, key := range actionRequired[kind] {
			if a[key] == nil || a[key] == "" {
				add(key, "required for this storage action")
			}
		}
		if a["resize"] == true && a["preserve"] != true {
			add("resize", "resizing requires preserve")
		}
		if kind == "mount" && a["path"] == nil && a["fstype"] != "swap" && a["device"] == nil {
			add("path", "select a mount point")
		}
		for _, key := range actionInputs[kind] {
			if kind == "mount" && a["spec"] != nil {
				continue
			}
			value := a[key]
			refs := []any{value}
			if slices.Contains([]string{"devices", "vdevs"}, key) {
				refs, _ = value.([]any)
			}
			if len(refs) == 0 {
				add(key, "select at least one earlier action")
			}
			for _, ref := range refs {
				name, _ := ref.(string)
				target, ok := ids[name]
				if !ok {
					add(key, "select an existing earlier storage action")
					break
				}
				if !compatibleAction(kind, key, target) {
					add(key, "incompatible storage action type")
					break
				}
			}
		}
		if id != "" {
			ids[id] = kind
		}
	}
	return list
}

func compatibleAction(kind, key, target string) bool {
	if target == "mount" {
		return false
	}
	switch key {
	case "volgroup":
		return target == "lvm_volgroup"
	case "pool":
		return target == "zpool"
	case "device":
		if kind == "mount" {
			return target == "format"
		}
		if kind == "partition" {
			return target == "disk" || target == "raid" || target == "bcache"
		}
	}
	return target != "format" && target != "lvm_volgroup"
}

var deviceKinds = []string{"ethernets", "wifis", "bridges", "bonds", "vlans", "tunnels", "vrfs", "dummy-devices", "modems", "virtual-ethernets", "nm-devices"}

func deviceIssues(data object) issues {
	n, base := netplan(data)
	var list issues
	devices := map[string]string{}
	add := func(kind, name, key, msg string) {
		p := append(slices.Clone(base), kind, name)
		if key != "" {
			p = append(p, key)
		}
		list = append(list, issue{p, msg})
	}
	for _, kind := range deviceKinds {
		group, _ := n[kind].(object)
		for _, name := range slices.Sorted(maps.Keys(group)) {
			if devices[name] != "" {
				add(kind, name, "", "duplicate interface ID")
			}
			devices[name] = kind
		}
	}
	edges := map[string][]string{}
	for _, name := range slices.Sorted(maps.Keys(devices)) {
		kind := devices[name]
		group, _ := n[kind].(object)
		dev, _ := group[name].(object)
		if dev == nil {
			add(kind, name, "", "expected an interface mapping")
			continue
		}
		if kind != "ethernets" && kind != "wifis" {
			report := func(msg string, path ...string) {
				list = append(list, issue{append(append(slices.Clone(base), kind, name), path...), msg})
			}
			checkAddresses(dev, false, report)
			dns, _ := dev["nameservers"].(object)
			checkAddresses(dns, true, report)
			checkRoutes(dev, report)
		}
		if dev["set-name"] != nil && dev["match"] == nil {
			add(kind, name, "set-name", "renaming requires a match rule")
		}
		if kind == "vlans" {
			var valid bool
			switch id := dev["id"].(type) {
			case int:
				valid = id >= 0 && id <= 4094
			case int64:
				valid = id >= 0 && id <= 4094
			}
			if !valid {
				add(kind, name, "id", "expected a VLAN ID from 0 to 4094")
			}
		}
		key := "interfaces"
		refs, ok := dev[key].([]any)
		if _, set := dev[key]; set && !ok {
			add(kind, name, key, "expected a list of interface IDs")
		}
		if kind == "vlans" {
			key = "link"
			refs = []any{dev[key]}
		}
		for _, r := range refs {
			ref, _ := r.(string)
			if devices[ref] == "" {
				add(kind, name, key, "select an interface defined in this network")
				continue
			}
			edges[name] = append(edges[name], ref)
		}
	}
	state := map[string]int{}
	var visit func(string)
	visit = func(name string) {
		state[name] = 1
		for _, ref := range edges[name] {
			if state[ref] == 1 {
				add(devices[name], name, "", "cyclic interface dependency")
			} else if state[ref] == 0 {
				visit(ref)
			}
		}
		state[name] = 2
	}
	for _, name := range slices.Sorted(maps.Keys(edges)) {
		if state[name] == 0 {
			visit(name)
		}
	}
	return list
}

func layoutIssues(layout object) issues {
	var list issues
	name, _ := layout["name"].(string)
	if strings.TrimSpace(name) != "" && !slices.Contains([]string{"direct", "lvm", "zfs", "btrfs", "hybrid"}, name) {
		list = append(list, issue{[]string{"storage", "layout", "name"}, "unknown layout · choose a supported layout"})
	}
	if match, set := layout["match"]; set {
		rules, ordered := match.([]any)
		if !ordered {
			rules = []any{match}
		}
		if len(rules) == 0 {
			list = append(list, issue{[]string{"storage", "layout", "match"}, "empty disk selection list"})
		}
		for i, rule := range rules {
			if selector, ok := rule.(object); ok {
				for _, key := range []string{"path", "serial", "model", "vendor", "id_path", "devpath"} {
					if value, set := selector[key]; set {
						text, _ := value.(string)
						if strings.TrimSpace(text) == "" {
							list = append(list, issue{[]string{"storage", "layout", "match", key}, "expected a non-empty disk selector"})
						}
					}
				}
			} else {
				list = append(list, issue{[]string{"storage", "layout", "match"}, fmt.Sprintf("expected a disk match mapping at position %d", i+1)})
			}
		}
	}
	return list
}

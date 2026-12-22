package config

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
)

// Only expose the guided controls while editing. The YAML pane and diff
// still mask the entire network, including arbitrary Netplan extensions.
func networkStatus(f *field, v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "On"
		}
		return "Off"
	case object:
		return fmt.Sprintf("%d fields", len(x))
	case []any:
		return fmt.Sprintf("%d items", len(x))
	}
	if f.schema.Validate(v) != nil {
		return "! invalid"
	}
	if f.typ == "string" || f.typ == "integer" {
		return clean(fmt.Sprint(v))
	}
	return "set"
}

func netplan(data object) (object, []string) {
	n, _ := data["network"].(object)
	if nested, ok := n["network"].(object); ok {
		return nested, []string{"network", "network"}
	}
	return n, []string{"network"}
}

// Validate common guided values without rejecting optional Netplan features
// such as address mappings, policy routes and enterprise authentication.
func networkIssues(data object) issues {
	n, base := netplan(data)
	var list issues
	for _, kind := range []string{"ethernets", "wifis"} {
		devices, _ := n[kind].(object)
		for _, key := range slices.Sorted(maps.Keys(devices)) {
			add := func(reason string, path ...string) {
				list = append(list, issue{append(append(slices.Clone(base), kind, key), path...), reason})
			}
			dev, ok := devices[key].(object)
			if !ok || strings.TrimSpace(key) == "" {
				add("expected a named interface with settings")
				continue
			}
			for _, k := range []string{"dhcp4", "dhcp6", "optional"} {
				if value, set := dev[k]; set {
					if _, ok := value.(bool); !ok {
						add("choose on or off", k)
					}
				}
			}
			if kind == "wifis" {
				checkAccessPoints(dev, add)
			}
			checkAddresses(dev, false, add)
			if value, exists := dev["nameservers"]; exists {
				if dns, ok := value.(object); ok {
					checkAddresses(dns, true, add)
				} else {
					add("expected DNS settings", "nameservers")
				}
			}
			checkRoutes(dev, add)
		}
	}
	return list
}

type netIssue func(reason string, path ...string)

func checkAccessPoints(dev object, add netIssue) {
	aps, _ := dev["access-points"].(object)
	if len(aps) == 0 {
		add("add a Wi-Fi access point", "access-points")
	}
	for _, ssid := range slices.Sorted(maps.Keys(aps)) {
		ap, ok := aps[ssid].(object)
		if !ok || ssid == "" || len(ssid) > 32 {
			add("expected a network name of 1–32 bytes and settings", "access-points")
			continue
		}
		if value, set := ap["password"]; set {
			password, _ := value.(string)
			if password == "" {
				add("enter a Wi-Fi password or remove it for an open network", "access-points")
			}
		}
	}
}

func checkAddresses(obj object, dns bool, add netIssue) {
	value, set := obj["addresses"]
	if !set {
		return
	}
	path := []string{"addresses"}
	if dns {
		path = []string{"nameservers", "addresses"}
	}
	items, ok := value.([]any)
	if !ok {
		add("expected a list of addresses", path...)
		return
	}
	for i, item := range items {
		text, _ := item.(string)
		if dns {
			if _, err := netip.ParseAddr(text); err != nil {
				add("enter a DNS IP without a prefix", append(path, index(i))...)
			}
		} else if _, advanced := item.(object); !advanced {
			if _, err := netip.ParsePrefix(text); err != nil {
				add("enter an IP with prefix length", append(path, index(i))...)
			}
		}
	}
}

func checkRoutes(dev object, add netIssue) {
	if value, set := dev["routes"]; set {
		routes, ok := value.([]any)
		if !ok {
			add("expected a list of routes", "routes")
		}
		for i, row := range routes {
			route, _ := row.(object)
			to, _ := route["to"].(string)
			_, ipErr := netip.ParseAddr(to)
			_, prefixErr := netip.ParsePrefix(to)
			if to != "default" && ipErr != nil && prefixErr != nil {
				add("set a route destination", "routes", index(i), "to")
			}
			if v, set := route["via"]; set {
				via, _ := v.(string)
				if _, err := netip.ParseAddr(via); err != nil {
					add("enter a gateway IP without a prefix", "routes", index(i), "via")
				}
			}
		}
	}
}

func (m *editor) hideInput(f *field) bool {
	if f.network && !f.complex() {
		return f.secret
	}
	return f.secret || m.profile.PrivatePath(f.path) || f.containsSecret()
}

// Paths in the form use * for map entries. Show the selected device and
// access point while editing, without including names in the public preview.
func (m *editor) displayPath(f *field) string {
	if !f.network {
		return f.path
	}
	parts := strings.Split(f.path, ".")
	for _, p := range append(slices.Clone(m.stack), m.page) {
		if p.section.network && p.section.name != "" && strings.HasSuffix(p.section.path, ".*") {
			i := strings.Count(p.section.path, ".")
			if i < len(parts) && parts[i] == "*" {
				parts[i] = p.section.name
			}
		}
	}
	if f.name != "" && strings.HasSuffix(f.path, ".*") {
		parts[len(parts)-1] = f.name
	}
	return strings.Join(parts, ".")
}

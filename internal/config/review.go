package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Select the built-in installer layer only. Arbitrary cloud-init user-data
// and similarly named fields in custom schemas are not installer directives.
func (m *editor) installer() object {
	e := m.opts.envelope
	if e.ubuntu == nil {
		return nil
	}
	if e.cloudRoot {
		inner, _ := m.data["autoinstall"].(object)
		return inner
	}
	return m.data
}

var diskDevice = regexp.MustCompile(`^/dev/(?:[svh]d[a-z]+|nvme[0-9]+n[0-9]+|mmcblk[0-9]+)$`)

func diskReview(storage object) (string, string) {
	if actions, ok := storage["config"].([]any); ok {
		disks, encrypted := 0, 0
		for _, item := range actions {
			action, _ := item.(object)
			switch action["type"] {
			case "disk":
				disks++
			case "dm_crypt":
				encrypted++
			}
		}
		return fmt.Sprintf("Manual · %d disk actions", disks), fmt.Sprintf("%d actions · %d dm_crypt", len(actions), encrypted)
	}
	layout, ok := storage["layout"].(object)
	if !ok {
		return "Installer selection", "Installer settings"
	}
	target := "Automatic · normally the largest disk"
	if val, set := layout["match"]; set {
		rules, ok := val.(object)
		switch {
		case !ok:
			target = "Ordered or custom disk selection"
		case len(rules) == 0:
			target = "Any disk · empty match"
		default:
			var labels []string
			for _, k := range []string{"serial", "path", "model", "vendor", "ssd", "size"} {
				if v, set := rules[k]; set {
					label := k
					if path, ok := v.(string); k == "path" && ok && diskDevice.MatchString(path) {
						label = path
					}
					if k == "size" && (v == "largest" || v == "smallest") {
						label = v.(string)
					}
					if k == "ssd" && v == true {
						label = "SSD"
					}
					if k == "ssd" && v == false {
						label = "rotational"
					}
					labels = append(labels, label)
				}
			}
			if len(labels) < len(rules) {
				labels = append(labels, "custom")
			}
			target = "Match by " + strings.Join(labels, ", ")
		}
	}
	name, _ := layout["name"].(string)
	if !slices.Contains([]string{"direct", "lvm", "zfs", "btrfs", "hybrid"}, name) {
		name = "custom"
	}
	encryption := "no encryption requested"
	if _, set := layout["password"]; set {
		encryption = "passphrase configured"
	}
	if layout["encrypted"] == true {
		encryption = "TPM encryption requested"
	}
	return target, name + " · " + encryption
}

func networkReview(data object) string {
	n, _ := netplan(data)
	if n == nil {
		return "Installer defaults"
	}
	var parts []string
	dhcp, static := false, false
	for _, kind := range []string{"ethernets", "wifis"} {
		devices, _ := n[kind].(object)
		if len(devices) == 0 {
			continue
		}
		label := "Ethernet"
		if kind == "wifis" {
			label = "Wi-Fi"
		}
		parts = append(parts, fmt.Sprintf("%d %s", len(devices), label))
		for _, value := range devices {
			dev, _ := value.(object)
			dhcp = dhcp || dev["dhcp4"] == true || dev["dhcp6"] == true
			addresses, _ := dev["addresses"].([]any)
			static = static || len(addresses) > 0
		}
	}
	if dhcp {
		parts = append(parts, "DHCP")
	}
	if static {
		parts = append(parts, "static")
	}
	if len(parts) == 0 {
		return "Custom Netplan"
	}
	return strings.Join(parts, " · ")
}

func (m *editor) reviewRows() []string {
	data := m.installer()
	if data == nil {
		return m.summary()
	}
	storage, _ := data["storage"].(object)
	target, layout := diskReview(storage)
	account := "Check login in user-data"
	if id, ok := data["identity"].(object); ok {
		account = "Installer account configured"
		if !m.opts.envelope.cloudRoot && !slices.Contains(m.opts.Sensitive, "identity.username") {
			if name, _ := id["username"].(string); name != "" {
				account = clean(name)
			}
		}
	}
	ssh, _ := data["ssh"].(object)
	access := "SSH server not requested"
	if ssh["install-server"] == true {
		keys, _ := ssh["authorized-keys"].([]any)
		access = fmt.Sprintf("Server enabled · %d keys", len(keys))
		if allowed, ok := ssh["allow-pw"].(bool); ok {
			if allowed {
				access += " · passwords allowed"
			} else {
				access += " · passwords disabled"
			}
		}
	}
	source := "Installer default"
	if src, ok := data["source"].(object); ok {
		if id, _ := src["id"].(string); id != "" {
			source = "Custom source"
			if !m.opts.envelope.cloudRoot && !slices.Contains(m.opts.Sensitive, "source.id") {
				source = clean(id)
			}
		}
	}
	finish := "Installer default"
	if data["shutdown"] == "poweroff" {
		finish = "Power off"
	} else if data["shutdown"] == "reboot" {
		finish = "Reboot"
	}
	rows := []string{warning.Render("  Installation may erase the target disk")}
	for _, row := range [][2]string{{"Target", target}, {"Layout", layout}, {"Network", networkReview(data)}, {"Account", account}, {"SSH", access}, {"Source", source}, {"Finish", finish}} {
		line := fmt.Sprintf("%-9s%s", row[0], row[1])
		for _, part := range strings.Split(ansi.Wrap(line, max(16, m.width-6), ""), "\n") {
			rows = append(rows, "  "+part)
		}
	}
	rows = append(rows, muted.Render("  Configuration fields"))
	return append(rows, m.summary()...)
}

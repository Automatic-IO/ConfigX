package config

import (
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sergeymakinen/go-crypt"
	"github.com/sergeymakinen/go-crypt/sha512"
)

var actionFields = map[string]string{
	"dasd":            "device_id blocksize disk_layout mode label preserve",
	"disk":            "serial path match ptable wipe grub_device preserve name",
	"partition":       "device size number offset flag wipe preserve resize grub_device partition_name partition_type name uuid",
	"format":          "volume fstype label uuid preserve extra_options",
	"mount":           "device path options spec fstype",
	"lvm_volgroup":    "name devices preserve",
	"lvm_partition":   "name volgroup size preserve wipe",
	"dm_crypt":        "volume dm_name key keyfile preserve",
	"raid":            "name raidlevel devices spare_devices preserve ptable wipe",
	"zpool":           "pool mountpoint vdevs pool_properties fs_properties",
	"zfs":             "pool volume properties",
	"bcache":          "name backing_device cache_device cache_mode preserve",
	"nvme_controller": "transport tcp_addr tcp_port",
}

func (m *editor) suggestionsFor(f *field) map[string]string {
	if f.secret || f.typ != "string" || f.unknown {
		return nil
	}
	path := strings.TrimPrefix(f.path, "autoinstall.")
	if m.opts.envelope.ubuntu != nil {
		switch path {
		case "source.id":
			if m.opts.envelope.mediaSources == nil {
				return ubuntuSources
			}
			return m.opts.envelope.mediaSources
		case "interactive-sections[]":
			out := map[string]string{"*": "All interactive sections"}
			for _, k := range profileFor(&field{schema: m.opts.envelope.ubuntu}).Interactive {
				out[k] = ""
			}
			return out
		}
	}
	if f.storage && strings.HasPrefix(path, "storage.config[].") {
		out := map[string]string{}
		switch path {
		case "storage.config[].fstype":
			for _, key := range strings.Fields("ext4 ext3 ext2 xfs btrfs fat32 fat16 swap vfat") {
				out[key] = ""
			}
		case "storage.config[].flag":
			for _, key := range strings.Fields("boot bios_grub swap raid lvm prep") {
				out[key] = ""
			}
		case "storage.config[].device", "storage.config[].volume", "storage.config[].volgroup", "storage.config[].devices[]", "storage.config[].vdevs[]", "storage.config[].spare_devices[]", "storage.config[].backing_device", "storage.config[].cache_device":
			for pos, p := range m.stack {
				if p.section.key() != "config" || !p.section.storage {
					continue
				}
				current := m.section
				if pos+1 < len(m.stack) {
					current = m.stack[pos+1].section
				}
				for i, item := range p.list() {
					if index(i) == current.key() {
						break
					}
					a, _ := item.(object)
					id, _ := a["id"].(string)
					kind, _ := a["type"].(string)
					action, _ := m.values["type"].(string)
					if id != "" && actionFields[kind] != "" && compatibleAction(action, f.key(), kind) {
						out[id] = kind
					}
				}
			}
		}
		return out
	}
	if f.network && (f.key() == "link" || strings.HasSuffix(f.path, ".interfaces[]")) {
		n, _ := netplan(m.installer())
		out := map[string]string{}
		for _, kind := range deviceKinds {
			group, _ := n[kind].(object)
			for name := range group {
				out[name] = kind
			}
		}
		return out
	}
	path = strings.TrimPrefix(path, "user-data.")
	if path == "keyboard.variant" {
		layout, _ := m.values["layout"].(string)
		path += "." + layout
	}
	if m.opts.envelope.cloud != nil {
		switch path {
		case "write_files[].permissions":
			return map[string]string{"0600": "Owner only", "0644": "Public read", "0700": "Owner executable", "0755": "Public executable"}
		case "users[].shell":
			return map[string]string{"/bin/bash": "Bash", "/bin/sh": "System shell", "/usr/sbin/nologin": "Disable shell login"}
		case "users[].groups[]":
			return map[string]string{"sudo": "Administrator", "adm": "System logs", "audio": "Audio devices", "video": "Video devices", "plugdev": "Removable devices"}
		}
	}
	return m.profile.Choices[path]
}

func (m *editor) loginPassword(f *field) bool {
	if f == nil || m.opts.envelope.ubuntu == nil || f.typ != "string" {
		return false
	}
	path := strings.TrimPrefix(strings.TrimPrefix(f.path, "autoinstall."), "user-data.")
	return path == "identity.password" && f.secret || path == "users[].passwd" || path == "users[].hashed_passwd"
}

func (m *editor) verifyLoginPassword(f *field) tea.Cmd {
	hash, _ := m.values[f.key()].(string)
	if hash == "" {
		m.message = "No password set · F6 to create one"
		return nil
	}
	// A configuration can supply its own cost. Bound the work on the UI thread.
	_, rounds, err := sha512.Params(hash)
	if err != nil || rounds < sha512.MinRounds {
		m.message = "Verification requires a valid SHA-512 crypt ($6$) hash"
		return nil
	}
	if rounds > 1_000_000 {
		m.message = "Verification limited to 1,000,000 rounds"
		return nil
	}
	m.pending = f
	m.reveal = false
	return m.startBox(passwordVerify, "", true)
}

func (m *editor) passwordKey(key tea.KeyMsg) tea.Cmd {
	switch key.String() {
	case "esc":
		m.closeInput()
	case "enter":
		text := m.box.Value()
		if text == "" || len(text) > 256 || strings.IndexByte(text, 0) >= 0 {
			m.message = "Enter a password of 1–256 bytes"
			return nil
		}
		if m.mode == passwordVerify {
			hash, _ := m.values[m.pending.key()].(string)
			err := sha512.Check(hash, text)
			m.closeInput()
			switch {
			case err == nil:
				m.message = "Password matches"
			case errors.Is(err, crypt.ErrPasswordMismatch):
				m.message = "Password does not match"
			default:
				m.message = "Unable to verify password hash"
			}
			return nil
		}
		if m.mode == passwordNew {
			m.firstPassword = text
			return m.startBox(passwordConfirm, "", true)
		}
		if text != m.firstPassword {
			m.firstPassword = ""
			m.message = "Passwords differ · try again"
			return m.startBox(passwordNew, "", true)
		}
		hash, err := sha512.NewHash(text, sha512.DefaultRounds)
		m.firstPassword = ""
		if err != nil {
			m.closeInput()
			m.message = "Unable to generate password hash"
			return nil
		}
		m.apply(m.pending, hash)
	default:
		var cmd tea.Cmd
		m.box, cmd = m.box.Update(key)
		return cmd
	}
	return nil
}

func (m *editor) suggestedID(kind string) string {
	for _, p := range m.stack {
		if p.section.storage && p.section.key() == "config" {
			used := map[string]bool{}
			for _, item := range p.values {
				a, _ := item.(object)
				if id, ok := a["id"].(string); ok {
					used[id] = true
				}
			}
			for i := 0; ; i++ {
				id := fmt.Sprintf("%s-%d", kind, i)
				if !used[id] {
					return id
				}
			}
		}
	}
	return ""
}

// Show identifiers while editing. Keep the surrounding cloud data private
// in previews, diffs and installation summaries.
func (m *editor) editableDetail(f *field) bool {
	if m.opts.envelope.cloud == nil || f.secret || f.unknown || f.complex() {
		return false
	}
	path := strings.TrimPrefix(strings.TrimPrefix(f.path, "autoinstall."), "user-data.")
	switch path {
	case "users[].name", "users[].shell", "users[].gecos", "users[].uid", "users[].lock_passwd", "write_files[].path", "write_files[].owner", "write_files[].permissions", "write_files[].encoding", "chpasswd.users[].name":
		return true
	}
	return false
}

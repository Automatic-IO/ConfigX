package config

import (
	"strings"

	"golang.org/x/crypto/ssh"
)

func validKey(key string) bool {
	key = strings.TrimSpace(key)
	if strings.ContainsAny(key, "\r\n") || len(key) > 65536 {
		return false
	}
	_, _, _, rest, err := ssh.ParseAuthorizedKey([]byte(key))
	return err == nil && len(rest) == 0
}

func keyIssues(value any, path ...string) issues {
	var list issues
	keys, _ := value.([]any)
	for i, item := range keys {
		if key, ok := item.(string); ok && !validKey(key) {
			list = append(list, issue{append(append([]string{}, path...), index(i)), "expected one SSH public key"})
		}
	}
	return list
}

func cloudIssues(doc object) issues {
	list := keyIssues(doc["ssh_authorized_keys"], "ssh_authorized_keys")
	users, _ := doc["users"].([]any)
	seen := map[string]bool{}
	for i, item := range users {
		user, _ := item.(object)
		if name, ok := user["name"].(string); ok {
			if seen[name] {
				list = append(list, issue{[]string{"users", index(i), "name"}, "duplicate account name"})
			}
			seen[name] = true
		}
		list = append(list, keyIssues(user["ssh_authorized_keys"], "users", index(i), "ssh_authorized_keys")...)
	}
	files, _ := doc["write_files"].([]any)
	for i, item := range files {
		file, _ := item.(object)
		if path, ok := file["path"].(string); ok && !strings.HasPrefix(path, "/") {
			list = append(list, issue{[]string{"write_files", index(i), "path"}, "use an absolute target path"})
		}
	}
	return list
}

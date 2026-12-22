package config

import (
	"strings"

	"go.yaml.in/yaml/v3"
)

// Match comments by mapping key. Match list items by stable identity when
// available, so reordering a storage plan keeps notes with the right disk.
func copyNotes(old, next *yaml.Node) {
	next.HeadComment = old.HeadComment
	next.LineComment = old.LineComment
	next.FootComment = old.FootComment
	if old.Kind != next.Kind {
		return
	}
	switch next.Kind {
	case yaml.MappingNode:
		byKey := map[string]int{}
		for i := 0; i < len(old.Content); i += 2 {
			byKey[old.Content[i].Value] = i
		}
		for i := 0; i < len(next.Content); i += 2 {
			if j, ok := byKey[next.Content[i].Value]; ok {
				copyNotes(old.Content[j], next.Content[i])
				copyNotes(old.Content[j+1], next.Content[i+1])
			}
		}
	case yaml.SequenceNode:
		byID := map[string][]*yaml.Node{}
		for _, v := range old.Content {
			key := noteID(v)
			byID[key] = append(byID[key], v)
		}
		for _, v := range next.Content {
			key := noteID(v)
			if matches := byID[key]; len(matches) > 0 {
				copyNotes(matches[0], v)
				byID[key] = matches[1:]
			}
		}
	}
}
func noteID(v *yaml.Node) string {
	if v.Kind == yaml.ScalarNode {
		return v.Tag + "=" + v.Value
	}
	if v.Kind == yaml.MappingNode {
		for _, key := range []string{"id", "name", "path"} {
			for i := 0; i < len(v.Content); i += 2 {
				if v.Content[i].Value == key {
					return key + "=" + v.Content[i+1].Value
				}
			}
		}
	}
	return ""
}
func notes(raw []byte) *yaml.Node {
	if len(raw) == 0 {
		return nil
	}
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			break
		}
		if i == 0 && trimmed == cloudHeader || strings.HasPrefix(trimmed, schemaPrefix) {
			lines[i] = ""
		}
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(strings.Join(lines, "\n")), &doc) != nil || len(doc.Content) != 1 {
		return nil
	}
	return doc.Content[0]
}

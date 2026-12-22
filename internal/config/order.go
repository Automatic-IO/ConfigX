package config

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Automatic-IO/ConfigX/profiles"
	"go.yaml.in/yaml/v3"
)

// Resolve profile-relative paths against the emitted document, including
// the optional outer cloud-config mapping and the target's user-data.
func (e *envelope) setOrder(p *profiles.Profile) {
	e.order = make(map[string][]string)
	add := func(prefix string, profile *profiles.Profile) {
		for path, keys := range profile.OutputOrder {
			e.order[joinPath(prefix, path)] = keys
		}
	}
	key := e.key
	if e.cloud != nil {
		cloud := profileFor(&field{schema: e.cloud})
		if e.cloudRoot {
			p = profileFor(&field{schema: e.ubuntu})
			key = p.CloudConfigKey
		}
		if key != "" {
			add("", cloud)
		}
		add(joinPath(key, "user-data"), cloud)
	} else if key != "" {
		e.order[""] = []string{key}
	}
	add(key, p)
}

func joinPath(parent, child string) string {
	if child == "" {
		return parent
	}
	if parent == "" {
		return child
	}
	return parent + "." + child
}

func compareKeys(keys []string, a, b string) int {
	rank := func(key string) int {
		if i := slices.Index(keys, key); i >= 0 {
			return i
		}
		return len(keys)
	}
	if n := cmp.Compare(rank(a), rank(b)); n != 0 {
		return n
	}
	return strings.Compare(a, b)
}

func (e envelope) sortFields(section *field, fields []*field) {
	if section.typ == "array" {
		return
	}
	keys := e.order[joinPath(e.key, section.path)]
	slices.SortStableFunc(fields, func(a, b *field) int {
		return compareKeys(keys, a.key(), b.key())
	})
}

// Move each mapping key together with its value. Recursing through sequence
// elements uses the same [] path notation as the form without sorting items.
func orderNode(node *yaml.Node, path string, order map[string][]string) {
	switch node.Kind {
	case yaml.SequenceNode:
		for _, item := range node.Content {
			orderNode(item, path+"[]", order)
		}
	case yaml.MappingNode:
		keys := order[path]
		type pair struct {
			key, value *yaml.Node
		}
		pairs := make([]pair, 0, len(node.Content)/2)
		for i := 0; i < len(node.Content); i += 2 {
			k, v := node.Content[i], node.Content[i+1]
			pairs = append(pairs, pair{k, v})
		}
		slices.SortFunc(pairs, func(a, b pair) int {
			return compareKeys(keys, a.key.Value, b.key.Value)
		})
		for i, p := range pairs {
			node.Content[2*i], node.Content[2*i+1] = p.key, p.value
			child := joinPath(path, p.key.Value)
			// Named maps such as Netplan interfaces share one field order.
			if wildcard := joinPath(path, "*"); order[wildcard] != nil && order[child] == nil {
				child = wildcard
			}
			orderNode(p.value, child, order)
		}
	}
}

package config

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Walk the real values to detect secret-only changes. Only display scalars
// from the separately redacted copies, never the originals.
func (m *editor) diff() []string {
	var lines []string
	var walk func(string, any, any, any, any, bool, bool)
	walk = func(path string, a, b, x, y any, had, has bool) {
		if had == has && reflect.DeepEqual(a, b) {
			return
		}
		before, aObj := a.(object)
		after, bObj := b.(object)
		left, _ := x.(object)
		right, _ := y.(object)
		if (aObj || !had) && (bObj || !has) && (left != nil || right != nil) && len(before)+len(after) > 0 {
			keys := slices.Sorted(maps.Keys(before))
			for key := range after {
				if _, ok := before[key]; !ok {
					keys = append(keys, key)
				}
			}
			slices.Sort(keys)
			hiddenChange := false
			for _, key := range keys {
				old, exists := before[key]
				now, present := after[key]
				_, showOld := left[key]
				_, showNew := right[key]
				if !showOld && !showNew {
					if exists != present || !reflect.DeepEqual(old, now) {
						hiddenChange = true
					}
					continue
				}
				walk(strings.TrimPrefix(path+"."+clean(key), "."), old, now, left[key], right[key], exists, present)
			}
			if hiddenChange {
				lines = append(lines, "~ "+path+"   hidden value changed")
			}
			return
		}
		prev, wasList := a.([]any)
		next, isList := b.([]any)
		oldList, _ := x.([]any)
		newList, _ := y.([]any)
		if (wasList || !had) && (isList || !has) && len(prev) == len(oldList) && len(next) == len(newList) && len(prev)+len(next) > 0 {
			for i := range max(len(prev), len(next)) {
				var p, q, r, s any
				if i < len(prev) {
					p, r = prev[i], oldList[i]
				}
				if i < len(next) {
					q, s = next[i], newList[i]
				}
				walk(fmt.Sprintf("%s[%d]", path, i), p, q, r, s, i < len(prev), i < len(next))
			}
			return
		}
		show := func(v any) string {
			switch v.(type) {
			case object:
				return "{}"
			case []any:
				return "[]"
			case nil:
				return "null"
			case string:
				if v != masked {
					return fmt.Sprintf("%q", v)
				}
			}
			return clean(fmt.Sprint(v))
		}
		switch {
		case !had:
			lines = append(lines, "+ "+path+"   "+show(y))
		case !has:
			lines = append(lines, "− "+path+"   "+show(x))
		case reflect.DeepEqual(x, y):
			lines = append(lines, "~ "+path+"   hidden value changed")
		default:
			lines = append(lines, "~ "+path+"   "+show(x)+" → "+show(y))
		}
	}
	base := m.opts.baseline
	if base == nil {
		base = object{}
	}
	walk("", base, m.data, m.redact(m.root, base), m.redact(m.root, m.data), true, true)
	return lines
}

func (m *editor) changeKey(k string) {
	end := max(0, len(m.changeRows)-m.capacity())
	switch k {
	case "esc", "f3":
		m.mode = m.previousMode
	case "j", "down":
		m.changeScroll++
	case "k", "up":
		m.changeScroll--
	case "right":
		for _, row := range m.changeRows {
			if ansi.StringWidth(row) > m.changeColumn+max(20, m.width-2) {
				m.changeColumn += 10
				break
			}
		}
	case "left":
		m.changeColumn = max(0, m.changeColumn-10)
	case "home":
		m.changeColumn = 0
		m.changeScroll = 0
	case "end":
		m.changeScroll = end
	case "pgdown":
		m.changeScroll += m.capacity()
	case "pgup":
		m.changeScroll -= m.capacity()
	}
	m.changeScroll = max(0, min(end, m.changeScroll))
}

func (m *editor) changeView() string {
	w := max(20, m.width-2)
	h := m.capacity()
	added, removed := 0, 0
	for _, r := range m.changeRows {
		if strings.HasPrefix(r, "+ ") {
			added++
		} else if strings.HasPrefix(r, "− ") {
			removed++
		}
	}
	modified := len(m.changeRows) - added - removed
	title := fmt.Sprintf(" CHANGES · +%d added   ~%d modified   −%d removed", added, modified, removed)
	if ansi.StringWidth(title) > w {
		title = fmt.Sprintf(" CHANGES +%d ~%d −%d", added, modified, removed)
	}
	lines := []string{accent.Render(ansi.Truncate(title, w, "…")), muted.Render(strings.Repeat("─", w))}
	start := min(m.changeScroll, max(0, len(m.changeRows)-h))
	if len(m.changeRows) == 0 {
		lines = append(lines, " No value changes")
	}
	for _, row := range m.changeRows[start:min(start+h, len(m.changeRows))] {
		lines = append(lines, ansi.Truncate(ansi.Cut(row, m.changeColumn, ansi.StringWidth(row)), w, "…"))
	}
	lines = append(lines, muted.Render(strings.Repeat("─", w)), ansi.Truncate(" ↑↓ Scroll  ←→ Pan  Esc Back   ·   Sensitive values hidden", w, "…"))
	return strings.Join(lines, "\n")
}

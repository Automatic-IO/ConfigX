package profiles

import "testing"

func TestMatchAndPrivacy(t *testing.T) {
	keys := []string{"version", "identity", "storage", "early-commands", "interactive-sections", "user-data"}
	p := Match(keys)
	if p.Fixed["version"] != 1 || !p.PrivatePath("network.ethernets") || !p.PrivatePath("late-commands[]") || p.PrivatePath("networking") {
		t.Fatal("profile matching or path boundary failed")
	}
	for i := range keys {
		partial := append([]string{}, keys[:i]...)
		partial = append(partial, keys[i+1:]...)
		generic := Match(partial)
		if generic.Title != "" || generic.Validate(map[string]any{}) != nil {
			t.Fatal("profile applied to unrelated schema")
		}
	}
	if p.Validate(map[string]any{"version": 1}) == nil {
		t.Fatal("version-only document allowed")
	}
	if err := p.Validate(map[string]any{"user-data": map[string]any{"users": []string{"default"}}}); err != nil {
		t.Fatal(err)
	}
}

package config

import (
	"maps"
	"slices"

	"github.com/Automatic-IO/ConfigX/profiles"
)

func profileFor(root *field) *profiles.Profile {
	return profiles.Match(slices.Collect(maps.Keys(root.schema.Properties)))
}

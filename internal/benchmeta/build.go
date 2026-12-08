// Package benchmeta describes the provenance of a benchmark executable.
package benchmeta

import (
	"runtime/debug"
	"strconv"
)

// BuildIdentity records build information available in the executable.
type BuildIdentity struct {
	Available     bool   `json:"available"`
	ModulePath    string `json:"module_path,omitempty"`
	ModuleVersion string `json:"module_version,omitempty"`
	VCSRevision   string `json:"vcs_revision,omitempty"`
	VCSModified   *bool  `json:"vcs_modified,omitempty"`
}

// IdentifyBuild preserves an unknown VCS modified state as an absent field.
func IdentifyBuild(info *debug.BuildInfo, ok bool) BuildIdentity {
	if !ok || info == nil {
		return BuildIdentity{}
	}
	identity := BuildIdentity{Available: true, ModulePath: info.Main.Path, ModuleVersion: info.Main.Version}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			identity.VCSRevision = setting.Value
		case "vcs.modified":
			if modified, err := strconv.ParseBool(setting.Value); err == nil {
				identity.VCSModified = &modified
			}
		}
	}
	return identity
}

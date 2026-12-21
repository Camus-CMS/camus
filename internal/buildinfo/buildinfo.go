// Package buildinfo names the version of Camus and of the binary.
package buildinfo

import "runtime/debug"

// Release is the version of Camus this code is: a semantic version, that of its latest release. A release sets it here
// and tags its commit v<Release>, and plugin/v<Release> for the module of the package for plugins, whose version go.mod
// requires; the commits after it say the same until the next. Extensions and themes name the versions of Camus they
// work with against it (camus in their manifest, see package catalog). It lives in the code, not only in a tag, so that
// every build knows it: one from a shallow clone, one of another module that builds Camus as a directory of its own.
const Release = "0.1.0"

// Version is the version of the binary: the version of its module, or else the commit it was built from; "" when it
// does not know (a test, a build outside a repository).
func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && len(setting.Value) >= 12 {
			return setting.Value[:12]
		}
	}
	return ""
}

package main

import "runtime/debug"

// version is the release's tag. The release build sets it with -ldflags.
var version = ""

// versionText is the release's tag, the module version a go install recorded,
// or "dev".
func versionText() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

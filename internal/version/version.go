// Package version reports the build-time version string.
package version

import "runtime/debug"

// Version is replaced at build time with -ldflags -X.
var Version = ""

// String returns the linker-injected version, the module version recorded by
// go install, or "dev" for an untagged local build.
func String() string {
	return resolve(Version, moduleVersion())
}

func moduleVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	return info.Main.Version
}

func resolve(linker, module string) string {
	if linker != "" {
		return linker
	}
	if module != "" && module != "(devel)" {
		return module
	}
	return "dev"
}

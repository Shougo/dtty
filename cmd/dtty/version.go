package main

import (
	"runtime/debug"
	"strings"

	"github.com/Shougo/dtty/internal/vt"
)

// version may be set by packagers with -ldflags "-X main.version=...";
// otherwise it comes from Go's build information.
var version = "dev"

// versionString picks the version to report, as ng does: the one given
// at link time, then the module version ("go install ...@v1.2.3"), then
// the VCS revision of a source checkout.
func versionString(override string, bi *debug.BuildInfo) string {
	if override != "" && override != "dev" {
		return override
	}
	if bi == nil {
		return "devel"
	}
	if v := bi.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	var rev string
	dirty := false
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "devel"
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	v := "devel-" + rev
	if dirty {
		v += "-dirty"
	}
	return v
}

// versionLine is what dtty -version prints, for example
// "dtty v0.1.0 (go1.26.0, libghostty-vt 1.1.0)".
func versionLine() string {
	bi, _ := debug.ReadBuildInfo()
	extra := []string{}
	if bi != nil {
		extra = append(extra, strings.TrimSpace(bi.GoVersion))
	}
	extra = append(extra, "libghostty-vt "+vt.LibraryVersion())
	return "dtty " + versionString(version, bi) + " (" + strings.Join(extra, ", ") + ")"
}

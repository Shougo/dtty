package gui

import (
	"os"
	"path/filepath"
	"strings"
)

// drircVar is the variable that points Mesa at its drirc.d directory.
const drircVar = "DRIRC_CONFIGDIR"

// drircSet is true when dtty set drircVar itself; childEnv then keeps it
// from the programs dtty starts.
var drircSet bool

// skipDrircScan points Mesa at an empty drirc.d directory.
//
// While it initializes EGL, Mesa parses every XML file in its drirc.d
// directory (/usr/share/drirc.d). Each entry there is a workaround for
// some other application or game; none applies to dtty. Skipping them
// made the first frame about 5 ms sooner (38.2 to 33.2 ms, median of 21
// runs on Wayland), the same trick and about the same gain as odango's.
//
// It does nothing when the user set the variable, and when a system-wide
// /etc/drirc exists, which Mesa also skips while the variable is set. The
// per-user ~/.drirc is read either way. Programs run by dtty do not get
// the variable (childEnv).
//
// It must be called before any other goroutine of dtty runs, as setenv
// is not safe while C code (fontconfig, SDL) may read the environment.
func skipDrircScan() {
	if _, ok := os.LookupEnv(drircVar); ok {
		return
	}
	if _, err := os.Stat("/etc/drirc"); err == nil {
		return
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return
	}
	dir := filepath.Join(cache, "dtty", "drirc.d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	if os.Setenv(drircVar, dir) == nil {
		drircSet = true
	}
}

// childEnv is the environment for a program dtty starts: its own, without
// the variable that skipDrircScan set.
func childEnv() []string {
	return withoutDrirc(os.Environ(), drircSet)
}

func withoutDrirc(env []string, set bool) []string {
	if !set {
		return env
	}
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, drircVar+"=") {
			out = append(out, kv)
		}
	}
	return out
}

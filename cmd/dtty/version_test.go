package main

import (
	"runtime/debug"
	"testing"
)

func TestVersionString(t *testing.T) {
	rev := func(r, modified string) *debug.BuildInfo {
		return &debug.BuildInfo{
			Main: debug.Module{Version: "(devel)"},
			Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: r},
				{Key: "vcs.modified", Value: modified},
			},
		}
	}
	tests := []struct {
		name     string
		override string
		bi       *debug.BuildInfo
		want     string
	}{
		{"ldflags", "v1.2.3", rev("0123456789abcdef", "false"), "v1.2.3"},
		{"no build info", "dev", nil, "devel"},
		{"go install", "dev", &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}}, "v0.1.0"},
		{"checkout", "dev", rev("0123456789abcdef", "false"), "devel-0123456789ab"},
		{"dirty", "dev", rev("0123456789abcdef", "true"), "devel-0123456789ab-dirty"},
		{"no revision", "dev", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "devel"},
	}
	for _, tt := range tests {
		if got := versionString(tt.override, tt.bi); got != tt.want {
			t.Errorf("%s: versionString = %q, want %q", tt.name, got, tt.want)
		}
	}
}

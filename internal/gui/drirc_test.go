package gui

import (
	"slices"
	"testing"
)

func TestWithoutDrirc(t *testing.T) {
	env := []string{"HOME=/home/a", "DRIRC_CONFIGDIR=/c/dtty/drirc.d", "DRIRC_CONFIGDIR_X=1"}
	if got := withoutDrirc(env, false); !slices.Equal(got, env) {
		t.Errorf("not set by dtty: got %q, want it unchanged", got)
	}
	want := []string{"HOME=/home/a", "DRIRC_CONFIGDIR_X=1"}
	if got := withoutDrirc(env, true); !slices.Equal(got, want) {
		t.Errorf("set by dtty: got %q, want %q", got, want)
	}
	if env[1] != "DRIRC_CONFIGDIR=/c/dtty/drirc.d" {
		t.Errorf("the input was changed: %q", env)
	}
}

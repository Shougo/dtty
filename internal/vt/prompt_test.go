package vt

import (
	"fmt"
	"testing"

	"github.com/Shougo/dtty/internal/screen"
)

// runCommand writes what a shell with OSC 133 marks does for a command
// that prints lines lines.
func runCommand(vt *Terminal, name string, lines int) {
	fmt.Fprintf(vt, "\x1b]133;A\x07$ \x1b]133;B\x07%s\r\n\x1b]133;C\x07", name)
	for i := range lines {
		fmt.Fprintf(vt, "%s %d\r\n", name, i)
	}
	fmt.Fprint(vt, "\x1b]133;D;0\x07")
}

// topRow is the text of the first row shown.
func topRow(t *testing.T, vt *Terminal) string {
	t.Helper()
	var s screen.Screen
	if _, err := vt.Sync(&s); err != nil {
		t.Fatal(err)
	}
	return s.Text(0)
}

func TestScrollPrompt(t *testing.T) {
	vt := newTerm(t, nil)
	for _, name := range []string{"one", "two", "three"} {
		runCommand(vt, name, 60)
	}
	fmt.Fprint(vt, "\x1b]133;A\x07$ \x1b]133;B\x07")
	bottom := topRow(t, vt)
	for i, s := range []struct {
		n    int
		want string
	}{
		{-1, "$ three"},
		{-1, "$ two"},
		{-1, "$ one"},
		{-1, "$ one"}, // no older prompt
		{1, "$ two"},
		{1, "$ three"},
		{1, bottom}, // the prompt being typed at
		{1, bottom},
		{-2, "$ two"},
	} {
		vt.ScrollPrompt(s.n)
		if got := topRow(t, vt); got != s.want {
			t.Fatalf("step %d (%+d): top row %q, want %q", i, s.n, got, s.want)
		}
	}

	// From the middle of an output, up goes to its own command.
	vt.Scroll(5)
	vt.ScrollPrompt(-1)
	if got := topRow(t, vt); got != "$ two" {
		t.Errorf("up from the output of two: top row %q", got)
	}
}

func TestScrollPromptWithoutMarks(t *testing.T) {
	vt := newTerm(t, nil)
	for i := range 100 {
		fmt.Fprintf(vt, "$ line %d\r\n", i)
	}
	vt.Scroll(-10)
	want := topRow(t, vt)
	for _, n := range []int{-1, 1} {
		vt.ScrollPrompt(n)
		if got := topRow(t, vt); got != want {
			t.Errorf("%+d: top row %q, want %q", n, got, want)
		}
	}
}

func TestAltScreen(t *testing.T) {
	vt := newTerm(t, nil)
	for _, s := range []struct {
		write string
		want  bool
	}{{"", false}, {"\x1b[?1049h", true}, {"\x1b[?1049l", false}} {
		vt.Write([]byte(s.write))
		if got := vt.AltScreen(); got != s.want {
			t.Errorf("after %q: AltScreen = %v", s.write, got)
		}
	}
}

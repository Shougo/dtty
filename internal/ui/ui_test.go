package ui

import (
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/vt"
)

// fake is a Platform without a window. Its events are functions run by
// Handle, given through events; a wake from the session arrives as
// wakeEvent and the end of the events as quitEvent.
type fake struct {
	u      *UI
	events chan Event

	mu        sync.Mutex
	painted   int
	presented int
	title     string
	attention int
	notes     []vt.Notification
	clipboard map[bool]string
	pointer   Pointer
	shown     bool
}

type wakeEvent struct{}
type quitEvent struct{}

func newFake() *fake {
	return &fake{events: make(chan Event, 64), clipboard: map[bool]string{}, shown: true}
}

func (f *fake) wake() { f.events <- wakeEvent{} }

func (f *fake) Wait(ms int) (Event, bool) {
	if ms < 0 {
		return <-f.events, true
	}
	select {
	case ev := <-f.events:
		return ev, true
	case <-time.After(time.Duration(ms) * time.Millisecond):
		return nil, false
	}
}

func (f *fake) Poll() (Event, bool) {
	select {
	case ev := <-f.events:
		return ev, true
	default:
		return nil, false
	}
}

func (f *fake) Kind(ev Event) EventKind {
	switch ev.(type) {
	case wakeEvent:
		return EventWake
	case quitEvent:
		return EventQuit
	}
	return EventOther
}

func (f *fake) Handle(ev Event) bool { return ev.(func(*UI) bool)(f.u) }

func (f *fake) PaintDirty() {
	f.u.Screen().TakeDirty()
	f.mu.Lock()
	f.painted++
	f.mu.Unlock()
}

func (f *fake) Present() {
	f.mu.Lock()
	f.presented++
	f.mu.Unlock()
}

func (f *fake) SetTitle(t string) { f.title = t }
func (f *fake) Attention()        { f.attention++ }
func (f *fake) Notify(title, body string) {
	f.notes = append(f.notes, vt.Notification{Title: title, Body: body})
}
func (f *fake) ClipboardText(primary bool) (string, bool) {
	t, ok := f.clipboard[primary]
	return t, ok
}
func (f *fake) SetClipboard(text string, primary bool) bool {
	f.clipboard[primary] = text
	return true
}
func (f *fake) SetPointer(p Pointer)  { f.pointer = p }
func (f *fake) ShowPointer(show bool) { f.shown = show }
func (f *fake) Mods() vt.Mods         { return 0 }

// start runs command in a UI on the fake platform, at 40x10 cells.
func start(t *testing.T, opt Options, command ...string) (*UI, *fake) {
	t.Helper()
	fonts, err := font.NewSet("monospace:h11", "", 96, 0)
	if err != nil {
		t.Skipf("no font: %v", err)
	}
	f := newFake()
	opt.Cols, opt.Rows = 40, 10
	opt.Command = command
	opt.TermName = "xterm-256color"
	u, err := New(opt, Hooks{Wake: f.wake, Env: os.Environ()})
	if err != nil {
		fonts.Close()
		t.Fatal(err)
	}
	f.u = u
	u.Attach(f)
	u.SetFonts(fonts)
	u.Resize(40*fonts.CellW, 10*fonts.CellH)
	return u, f
}

// run runs the UI until the program exits or quits, at most for 10 s.
func run(t *testing.T, u *UI) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- u.Run() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return")
	}
}

func screenText(u *UI) string {
	var b strings.Builder
	s := u.Screen()
	for r := 0; r < s.Height; r++ {
		b.WriteString(s.Text(r))
		b.WriteByte('\n')
	}
	return b.String()
}

func TestOutputIsPresented(t *testing.T) {
	u, f := start(t, Options{}, "sh", "-c", `printf '\033]2;the title\007hello'; sleep 0.3`)
	run(t, u)
	text := screenText(u)
	title := f.title
	u.Close()
	if !strings.Contains(text, "hello") {
		t.Errorf("screen:\n%s", text)
	}
	if title != "the title" {
		t.Errorf("title %q", title)
	}
	if f.painted == 0 || f.presented == 0 {
		t.Errorf("painted %d, presented %d", f.painted, f.presented)
	}
}

// key types r as the SDL platform delivers it: the key, then its text.
func key(f *fake, r rune) {
	k := ghostty.KeyA + ghostty.Key(r-'a')
	f.events <- func(u *UI) bool {
		return u.KeyDown(KeyPress{Event: vt.KeyEvent{Key: k, Unshifted: r}, Known: true,
			Unshifted: r, TextFollows: true})
	}
	f.events <- func(u *UI) bool { return u.Commit(string(r)) }
}

func TestTypedKeysReachTheProgram(t *testing.T) {
	u, f := start(t, Options{HidePointerWhileTyping: true},
		"sh", "-c", `stty -echo; read line; printf 'got:%s' "$line"; sleep 0.3`)
	time.Sleep(200 * time.Millisecond) // stty has run
	for _, r := range "abc" {
		key(f, r)
	}
	// Enter sends at once (no text follows).
	f.events <- func(u *UI) bool {
		return u.KeyDown(KeyPress{Event: vt.KeyEvent{Key: ghostty.KeyEnter}, Known: true})
	}
	run(t, u)
	text := screenText(u)
	u.Close()
	if !strings.Contains(text, "got:abc") {
		t.Errorf("screen:\n%s", text)
	}
	if f.shown {
		t.Error("the pointer is not hidden after typing")
	}
}

func TestPasteFromTheClipboard(t *testing.T) {
	u, f := start(t, Options{}, "sh", "-c", `stty -echo; read line; printf 'got:%s' "$line"; sleep 0.3`)
	time.Sleep(200 * time.Millisecond)
	f.clipboard[false] = "pasted\n"
	f.events <- func(u *UI) bool {
		return u.KeyDown(KeyPress{Mods: vt.ModShift, Special: KeyInsert})
	}
	run(t, u)
	text := screenText(u)
	u.Close()
	if !strings.Contains(text, "got:pasted") {
		t.Errorf("screen:\n%s", text)
	}
}

func TestQuit(t *testing.T) {
	u, f := start(t, Options{}, "sleep", "30")
	f.events <- quitEvent{}
	start := time.Now()
	run(t, u)
	u.Close() // hangs up the program
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("quit took %v", d)
	}
}

// TestOSC52 puts what the program writes with OSC 52 in the clipboard,
// without a toast.
func TestOSC52(t *testing.T) {
	// "osc52 text" in base64.
	u, f := start(t, Options{}, "sh", "-c", `printf '\033]52;c;b3NjNTIgdGV4dA==\007done'; sleep 0.3`)
	run(t, u)
	toast := u.Toast()
	u.Close()
	if f.clipboard[false] != "osc52 text" {
		t.Errorf("clipboard %q", f.clipboard[false])
	}
	if toast != "" {
		t.Errorf("toast %q", toast)
	}
}

// A notification (OSC 9, OSC 777) is shown, with attention, only while
// the window is not focused, also when it is the program's last output.
func TestNotification(t *testing.T) {
	for _, focused := range []bool{false, true} {
		u, f := start(t, Options{}, "sh", "-c", `sleep 0.3; printf '\033]777;notify;build;done\007'; sleep 1.2; printf '\033]9;bye\007'`)
		f.events <- func(u *UI) bool { u.Focus(focused); return false }
		run(t, u)
		u.Close()
		var want []vt.Notification
		if !focused {
			want = []vt.Notification{{Title: "build", Body: "done"}, {Title: "dtty", Body: "bye"}}
		}
		if !slices.Equal(f.notes, want) || f.attention != len(want) {
			t.Errorf("focused %v: notifications %q, attention %d times", focused, f.notes, f.attention)
		}
	}
}

// Without a session, Ctrl+Shift+Q does not end dtty: Run returns only
// when the program exits.
func TestCtrlShiftQWithoutSession(t *testing.T) {
	u, f := start(t, Options{}, "sh", "-c", `sleep 0.3; printf done; sleep 0.3`)
	f.events <- func(u *UI) bool { return u.KeyDown(ctrlShiftQ) }
	run(t, u)
	text := screenText(u)
	detached := u.detach
	u.Close()
	if detached || !strings.Contains(text, "done") {
		t.Errorf("detached %v, screen:\n%s", detached, text)
	}
}

// ctrlShiftArrow is Ctrl+Shift+Up or Ctrl+Shift+Down.
func ctrlShiftArrow(k ghostty.Key, special SpecialKey) KeyPress {
	const m = vt.ModCtrl | vt.ModShift
	return KeyPress{Mods: m, Known: true, Special: special, Event: vt.KeyEvent{Key: k, Mods: m}}
}

var (
	promptUp   = ctrlShiftArrow(ghostty.KeyArrowUp, KeyUp)
	promptDown = ctrlShiftArrow(ghostty.KeyArrowDown, KeyDown)
)

// promptScript prints two commands with 30 lines of output each, marked
// with OSC 133, and a prompt.
const promptScript = `for c in one two; do
printf '\033]133;A\007$ \033]133;B\007%s\r\n\033]133;C\007' $c
i=0; while [ $i -lt 30 ]; do echo "$c $i"; i=$((i+1)); done
done
printf '\033]133;A\007$ \033]133;B\007ready'
`

func TestPromptKeys(t *testing.T) {
	u, f := start(t, Options{Scrollback: 1000}, "sh", "-c", promptScript+`sleep 1`)
	var tops []string
	go func() {
		time.Sleep(300 * time.Millisecond) // the output is there
		for _, k := range []KeyPress{promptUp, promptUp, promptUp, promptDown} {
			f.events <- func(u *UI) bool { return u.KeyDown(k) }
			time.Sleep(100 * time.Millisecond)
			f.events <- func(u *UI) bool { tops = append(tops, u.Screen().Text(0)); return false }
		}
	}()
	run(t, u)
	u.Close()
	if got, want := strings.Join(tops, ","), "$ two,$ one,$ one,$ two"; got != want {
		t.Errorf("top rows %s, want %s", got, want)
	}
}

// A touchpad scrolls a fraction of a notch at a time, sideways too: the
// program gets one report for a whole notch.
func TestWheelSideways(t *testing.T) {
	u, f := start(t, Options{}, "sh", "-c", `stty raw -echo; printf '\033[?1000h\033[?1006h'; `+
		`n=$(timeout --foreground 1 cat | tr M '\n' | grep -c '<67;'); printf 'got:%s.' "$n"; sleep 0.3`)
	go func() {
		time.Sleep(300 * time.Millisecond) // the modes are set
		for range 20 {
			f.events <- func(u *UI) bool { return u.MouseWheel(Wheel{DX: 0.125}) }
		}
	}()
	run(t, u)
	text := screenText(u)
	u.Close()
	if !strings.Contains(text, "got:2.") {
		t.Errorf("2.5 notches to the right; screen:\n%s", text)
	}
}

// Text the input method commits without a key press (fullwidth space,
// digits) is not taken for that of a chord pressed and released before.
func TestCommitAfterChord(t *testing.T) {
	u, f := start(t, Options{}, "sh", "-c", `stty -echo; trap '' INT; read line; printf 'got:%s' "$line"; sleep 0.3`)
	time.Sleep(200 * time.Millisecond)
	chord := vt.KeyEvent{Key: ghostty.KeyC, Mods: vt.ModCtrl, Unshifted: 'c'}
	f.events <- func(u *UI) bool {
		return u.KeyDown(KeyPress{Event: chord, Known: true, Mods: vt.ModCtrl, Unshifted: 'c', TextFollows: true})
	}
	f.events <- func(u *UI) bool { return u.Commit("c") } // the chord's own text
	f.events <- func(u *UI) bool {
		return u.KeyDown(KeyPress{Event: chord, Known: true, Mods: vt.ModCtrl, Unshifted: 'c', TextFollows: true})
	}
	f.events <- func(u *UI) bool { u.KeyUp(chord); return false }
	f.events <- func(u *UI) bool { return u.Commit("12") }
	f.events <- func(u *UI) bool { return u.Commit("3\n") }
	run(t, u)
	text := screenText(u)
	u.Close()
	if !strings.Contains(text, "got:123") {
		t.Errorf("screen:\n%s", text)
	}
}

// altShiftO is Alt+Shift+O as the platforms deliver it, with its text.
var altShiftO = KeyPress{Known: true, Mods: vt.ModAlt | vt.ModShift, Unshifted: 'o', TextFollows: true,
	Event: vt.KeyEvent{Key: ghostty.KeyO, Mods: vt.ModAlt | vt.ModShift, Text: "O", Unshifted: 'o'}}

// Alt+Shift+O is sent at once with its own text. If the platform or the
// input method delivers the text as well, it is not typed again.
func TestAltShiftKey(t *testing.T) {
	u, f := start(t, Options{}, "sh", "-c",
		`stty -echo; read -r line; printf 'got:%s.' "$line" | cat -v; sleep 0.3`)
	time.Sleep(200 * time.Millisecond) // stty has run
	f.events <- func(u *UI) bool { return u.KeyDown(altShiftO) }
	f.events <- func(u *UI) bool { return u.Commit("O") }
	f.events <- func(u *UI) bool { return u.Commit("\n") }
	run(t, u)
	text := screenText(u)
	u.Close()
	if !strings.Contains(text, "got:^[O.") {
		t.Errorf("screen:\n%s", text)
	}
}

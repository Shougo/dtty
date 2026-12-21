// Package ui is the part of dtty's front end that does not depend on
// how the terminal is shown: what keys, the mouse and the program's
// output do to the terminal and the screen, the timers (cursor blinking,
// password input, selection autoscroll, animated images, toasts), and
// when to paint and present.
//
// A Platform (the SDL window in package gui; later the KMS console)
// waits for events, turns them into calls of the UI, and paints what the
// UI's screen holds. The program and its terminal are in package
// session.
package ui

import (
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/session"
	"github.com/Shougo/dtty/internal/vt"
)

// Options configure a UI.
type Options struct {
	Cols, Rows int
	// Font is a font list in the 'guifont' form ng uses:
	// "Family One,Family Two:h11".
	Font string
	// FontWide is a font list for double-width characters, tried before
	// Font, in the same form ('guifontwide' in ng); "" for none.
	FontWide string
	// Linespace is extra pixels between rows.
	Linespace int
	// Colors are the default colors.
	Colors vt.Colors
	// CursorText is the color of the text under a block cursor, or nil
	// for the cell's background color.
	CursorText *screen.Color
	// CursorStyle is the default cursor shape, or nil for a block.
	CursorStyle *screen.CursorShape
	// CursorBlink is whether the cursor may blink. When true it blinks
	// unless a program asks for a steady one (DECSCUSR); when false it
	// never blinks, whatever programs ask.
	CursorBlink bool
	// Selection are the colors of selected text.
	Selection vt.SelectionColors
	// CopyOnSelect is where a mouse selection is copied.
	CopyOnSelect CopyOnSelect
	// HidePointerWhileTyping hides the mouse pointer when a key is typed,
	// until the mouse is used again.
	HidePointerWhileTyping bool
	// Link configures links under the mouse pointer.
	Link LinkOptions
	// Command is the program to run, with its arguments.
	Command []string
	// TermName is $TERM for the program.
	TermName string
	// Scrollback is the maximum number of scrollback lines.
	Scrollback uint
	// Trace receives a log of startup steps, or nil.
	Trace io.Writer
	// Start is when the process started, for the trace.
	Start time.Time
	// Stats receives, when dtty exits, counts of the work done (bytes
	// of output, time spent parsing, copying cells, painting and
	// presenting, cgo calls), or nil.
	Stats io.Writer
	// Conn, if not nil, is a connection to a session daemon: the
	// program runs there (docs/vt-design.md, stage 2), and Command,
	// TermName, Scrollback and the colors are the daemon's business.
	Conn net.Conn
	// Version is this build's version, which the daemon must share.
	Version string
}

// Event is an event of the platform, opaque to the UI.
type Event any

// EventKind is what the UI needs to know about an event.
type EventKind int

const (
	// EventOther is input or a window event: the platform handles it
	// (Platform.Handle).
	EventOther EventKind = iota
	// EventWake says that the session fed output or the program exited
	// (see session.Options.Wake).
	EventWake
	// EventQuit asks dtty to exit.
	EventQuit
)

// Pointer is a mouse pointer shape.
type Pointer int

const (
	PointerArrow Pointer = iota
	PointerText
	PointerLink
)

// Platform is what a front end does for the UI.
type Platform interface {
	// Wait waits for an event for at most ms milliseconds (-1: no
	// limit). It is called without the session's lock.
	Wait(ms int) (Event, bool)
	// Poll returns a pending event without waiting.
	Poll() (Event, bool)
	// Kind tells what ev is.
	Kind(ev Event) EventKind
	// Handle handles an input or window event, calling the UI, and
	// reports whether the window must be presented again.
	Handle(ev Event) bool
	// PaintDirty paints the rows of the UI's screen that changed
	// (Screen.TakeDirty) into what it keeps between frames.
	PaintDirty()
	// Present shows a frame: what PaintDirty painted, with the images,
	// the cursor and the overlays. It must not touch the terminal; it is
	// called without the session's lock.
	Present()
	// SetTitle sets the window title.
	SetTitle(title string)
	// Attention asks the user to look at the window (urgency).
	Attention()
	// Notify shows a desktop notification, if there is a desktop. It
	// must not wait for the notification server.
	Notify(title, body string)
	// ClipboardText returns the text of the clipboard, or of the
	// primary selection.
	ClipboardText(primary bool) (string, bool)
	// SetClipboard copies text to the clipboard, or to the primary
	// selection, and reports whether it did.
	SetClipboard(text string, primary bool) bool
	// SetPointer sets the shape of the mouse pointer.
	SetPointer(p Pointer)
	// ShowPointer shows or hides the mouse pointer.
	ShowPointer(show bool)
	// Mods returns the modifier keys held now.
	Mods() vt.Mods
}

// UI is the state of a front end that is not specific to it. Everything
// is owned by the platform's main thread; the terminal is guarded by the
// session's lock (see session.Session).
type UI struct {
	opt Options
	p   Platform
	// t is the program and its terminal.
	t Terminal
	// session is set when t is a session daemon's terminal; detach is
	// set by Ctrl+Shift+Q then, to leave the session running and exit.
	session, detach bool
	scr             *screen.Screen
	// env is the environment for programs dtty starts (links).
	env []string

	fonts      *font.Set
	pixW, pixH int
	focused    bool
	drawn      bool // painted since the last present
	preedit    paint.Preedit
	refreshAt  []time.Time // when to repaint again after a size change
	// gotOutput is for the trace: the program has written.
	gotOutput bool

	mouse mouseState
	// toast is a message shown over the window until toastUntil.
	toast      string
	toastUntil time.Time
	// blinkOff is set while a blinking cursor is in its hidden phase;
	// blinkAt is when it next changes (zero: not blinking).
	blinkOff bool
	blinkAt  time.Time
	// passwordAt is when to look at the pty's mode again for password
	// input, until passwordUntil (see watchPassword).
	passwordAt    time.Time
	passwordUntil time.Time

	// pending is a key press waiting for its text (see KeyDown), to be
	// encoded together.
	pending *vt.KeyEvent
	// inputAt is when input was last sent to the program (see coalesce).
	inputAt time.Time
	// suppressText drops the next text: the key press was already sent
	// (a Ctrl or Alt chord).
	suppressText bool

	// animAt is when the next frame of an animated image is due.
	animAt time.Time

	trace      io.Writer
	traceStart time.Time
	stats      *Stats // nil unless Options.Stats is set

	// termDirty is set when output was fed to the terminal and the
	// screen has not been synced from it yet. The sync and paint wait
	// until the frame is presented (see drain), so that output arriving
	// in many pieces within one frame is copied and painted once.
	termDirty bool
}

// Hooks are what New needs from the platform before it runs.
type Hooks struct {
	// Wake interrupts the platform's Wait from another goroutine; see
	// session.Options.Wake.
	Wake func()
	// Env is the environment for the program and for link commands.
	Env []string
}

// New starts the program on a pty, in parallel with whatever the
// platform does next (a shell reads its startup files while the window
// is being created), and returns the UI with the session's lock held;
// Close releases it. The program gets its real size once the platform
// calls Resize.
func New(opt Options, h Hooks) (*UI, error) {
	u := &UI{
		opt:        opt,
		focused:    true,
		trace:      opt.Trace,
		traceStart: opt.Start,
		env:        h.Env,
	}
	u.mouse.reported = map[vt.MouseButton]bool{}
	if u.traceStart.IsZero() {
		u.traceStart = time.Now()
	}
	if opt.Conn != nil {
		r, err := dialRemote(opt.Conn, opt.Version, h.Wake)
		if err != nil {
			return nil, err
		}
		u.t = r
		u.session = true
		u.Mark("session attached")
	} else {
		so := SessionOptions(opt, h.Env)
		so.Wake, so.Mark = h.Wake, u.Mark
		if opt.Stats != nil {
			u.stats = newStats()
			so.Written = u.stats.written
			so.Counts = &u.stats.feed
		}
		sess, err := session.Start(so)
		if err != nil {
			return nil, err
		}
		u.t = sess
	}
	u.scr = screen.New(opt.Cols, opt.Rows)
	if opt.CursorText != nil {
		u.scr.CursorText, u.scr.HasCursorText = *opt.CursorText, true
	}
	return u, nil
}

// SessionOptions are the options of the session that runs the program
// with env, in this process or in a session daemon. Wake is for the
// caller to set.
func SessionOptions(opt Options, env []string) session.Options {
	return session.Options{
		Command: opt.Command, Env: env, TermName: opt.TermName,
		Cols: opt.Cols, Rows: opt.Rows,
		Terminal: vt.Options{
			TermName:    opt.TermName,
			Scrollback:  opt.Scrollback,
			Colors:      opt.Colors,
			CursorStyle: opt.CursorStyle,
			CursorBlink: &opt.CursorBlink,
			Selection:   opt.Selection,
		},
	}
}

// Close ends the program and the terminal (or detaches from a session
// daemon, which keeps them), reports the stats and
// releases the session's lock.
func (u *UI) Close() {
	u.t.Close()
	if u.stats != nil {
		u.stats.report(u.opt.Stats)
	}
	u.t.Unlock()
}

// Attach sets the platform. It must be called before anything that
// paints, presents or reaches the platform.
func (u *UI) Attach(p Platform) { u.p = p }

// Mark writes a startup step to the trace.
func (u *UI) Mark(what string) {
	if u.trace != nil {
		ms := float64(time.Since(u.traceStart).Microseconds()) / 1000
		fmt.Fprintf(u.trace, "%10.3f %s\n", ms, what)
	}
}

// Options returns the options the UI was made with.
func (u *UI) Options() Options { return u.opt }

// Screen is what to draw. The platform reads it while painting and
// presenting.
func (u *UI) Screen() *screen.Screen { return u.scr }

// Fonts are the fonts the screen is drawn with.
func (u *UI) Fonts() *font.Set { return u.fonts }

// PixelSize is the size of the drawing area in pixels.
func (u *UI) PixelSize() (w, h int) { return u.pixW, u.pixH }

// Focused reports whether the window has the keyboard focus.
func (u *UI) Focused() bool { return u.focused }

// CursorShown reports whether the cursor is drawn now: false in the
// hidden phase of blinking, unless the input method is composing.
func (u *UI) CursorShown() bool { return !u.blinkOff || u.preedit.Text != "" }

// Preedit is the text the input method is composing.
func (u *UI) Preedit() paint.Preedit { return u.preedit }

// Toast is the message shown over the window, or "".
func (u *UI) Toast() string { return u.toast }

// GotOutput reports whether the program has written anything yet.
func (u *UI) GotOutput() bool { return u.gotOutput }

// Stats are the counts for -stats, or nil.
func (u *UI) Stats() *Stats { return u.stats }

// SetFonts replaces the fonts (the old ones are closed) and marks every
// row to be painted again. The platform drops what it cached for the
// old fonts itself.
func (u *UI) SetFonts(f *font.Set) {
	if u.fonts != nil {
		u.fonts.Close()
	}
	u.fonts = f
	u.scr.MarkAllDirty()
}

// Resize fits the grid, the terminal and the pty to a drawing area of
// w x h pixels.
func (u *UI) Resize(w, h int) {
	u.pixW, u.pixH = w, h
	cols := max(1, u.pixW/u.fonts.CellW)
	rows := max(1, u.pixH/u.fonts.CellH)
	if err := u.t.Resize(cols, rows, u.fonts.CellW, u.fonts.CellH); err != nil {
		return
	}
	u.scr.MarkAllDirty()
}

// RefreshAfterResize repaints the whole window again a few frames after
// it is shown or its size changes. ng needed this on ntw (Wayland,
// OpenGL): frames presented within about 10 ms of the first configure
// missed their lower part. Repainting at 16, 33 and 50 ms costs three
// repaints per size change.
func (u *UI) RefreshAfterResize() {
	now := time.Now()
	u.refreshAt = append(u.refreshAt[:0], now.Add(16*time.Millisecond),
		now.Add(33*time.Millisecond), now.Add(50*time.Millisecond))
}

// Frame coalescing, as in ng: after output arrives, wait until the
// program has been quiet for quietMs before presenting, but never longer
// than maxDelay (one 60 Hz frame), so that one change written in several
// pieces is shown once.
const (
	quietMs  = 4
	maxDelay = 16 * time.Millisecond
	// inputEcho is how long after input output is taken as its answer
	// and presented without coalescing.
	inputEcho = 50 * time.Millisecond
)

// Run handles events until the program exits or the platform asks to
// quit.
func (u *UI) Run() error {
	// The program's last output is not synced when it exits, but may
	// hold a notification ("make; notify").
	defer u.notify()
	for {
		u.timers()
		ev, got := u.wait()
		if !got {
			ev = nil
		}
		present, closed := u.drain(ev)
		if closed {
			return nil
		}
		if u.drawn {
			p, closed := u.coalesce()
			if closed {
				return nil
			}
			present = present || p
		}
		if u.drawn || present {
			u.drawn = false
			u.Present()
		}
	}
}

// cursorBlinkInterval is how long a blinking cursor stays shown, then
// hidden (Ghostty and GTK use 600 ms).
const cursorBlinkInterval = 600 * time.Millisecond

// timers runs what is due: repaints after a size change (see
// RefreshAfterResize), selection autoscroll, cursor blinking, the
// frames of animated images and the end of a toast.
func (u *UI) timers() {
	now := time.Now()
	present := false
	if len(u.refreshAt) > 0 && !now.Before(u.refreshAt[0]) {
		for len(u.refreshAt) > 0 && !now.Before(u.refreshAt[0]) {
			u.refreshAt = u.refreshAt[1:]
		}
		u.scr.MarkAllDirty()
		u.p.PaintDirty()
		present = true
	}
	if due(u.mouse.autoscrollAt, now) {
		u.autoscroll()
		present = true
	}
	if due(u.blinkAt, now) {
		u.blinkOff = !u.blinkOff
		u.blinkAt = now.Add(cursorBlinkInterval)
		present = true
	}
	if due(u.passwordAt, now) {
		u.passwordAt = time.Time{}
		if now.Before(u.passwordUntil) {
			u.passwordAt = now.Add(passwordPoll)
		}
		if u.checkPassword() {
			present = true
		}
	}
	if due(u.animAt, now) {
		u.animAt = time.Time{}
		u.TerminalChanged() // animates, then copies the new frames
		present = true
	}
	if due(u.toastUntil, now) {
		u.toast, u.toastUntil = "", time.Time{}
		present = true
	}
	if present {
		u.drawn = false
		u.Present()
	}
}

// due reports whether the timer t is set and has expired.
func due(t, now time.Time) bool { return !t.IsZero() && !now.Before(t) }

// nextTimer returns the earliest pending timer, or false for none.
func (u *UI) nextTimer() (time.Time, bool) {
	var next time.Time
	for _, t := range []time.Time{u.mouse.autoscrollAt, u.blinkAt, u.toastUntil, u.animAt, u.passwordAt} {
		if !t.IsZero() && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	if len(u.refreshAt) > 0 && (next.IsZero() || u.refreshAt[0].Before(next)) {
		next = u.refreshAt[0]
	}
	return next, !next.IsZero()
}

// wait waits for the next event, or until the next timer is due (false).
func (u *UI) wait() (Event, bool) {
	if next, ok := u.nextTimer(); ok {
		ms := max(1, int(time.Until(next)/time.Millisecond)+1)
		return u.waitEvent(ms)
	}
	return u.waitEvent(-1)
}

// waitEvent waits for an event, for at most ms milliseconds (-1: no
// limit). The reader can feed the terminal meanwhile.
func (u *UI) waitEvent(ms int) (Event, bool) {
	u.t.Unlock()
	ev, got := u.p.Wait(ms)
	u.t.Lock()
	return ev, got
}

// updateBlink starts or stops the cursor blinking. A blinking cursor
// blinks only in a focused window; input restarts it in its shown phase
// (see resetBlink).
func (u *UI) updateBlink() {
	c := u.scr.Cursor
	if !u.opt.CursorBlink || !c.Blink || !c.Visible || !u.focused || u.scr.PasswordInput {
		if u.blinkOff {
			u.blinkOff = false
			u.drawn = true
		}
		u.blinkAt = time.Time{}
		return
	}
	if u.blinkAt.IsZero() {
		u.blinkAt = time.Now().Add(cursorBlinkInterval)
	}
}

// passwordPoll is how often the pty's mode is read while watching for
// password input (Ghostty reads it every 200 ms, all the time).
const passwordPoll = 200 * time.Millisecond

// passwordWatch is how long after the last output or input the pty's
// mode is still read. A program changes the mode around its output (the
// prompt) or the user's input (the Enter that ends the password), so an
// idle terminal need not wake up for it.
const passwordWatch = 2 * time.Second

// watchPassword looks at the pty's mode now, and again every
// passwordPoll for passwordWatch. It is called on output and input.
func (u *UI) watchPassword() {
	if u.checkPassword() {
		u.drawn = true
	}
	now := time.Now()
	u.passwordUntil = now.Add(passwordWatch)
	if u.passwordAt.IsZero() {
		u.passwordAt = now.Add(passwordPoll)
	}
}

// checkPassword updates the padlock cursor from the pty's mode and
// reports whether it changed.
func (u *UI) checkPassword() bool {
	on := u.t.PasswordInput()
	if on == u.scr.PasswordInput {
		return false
	}
	u.scr.PasswordInput = on
	u.updateBlink()
	return true
}

// resetBlink shows the cursor again and restarts its blinking, so that
// it stays visible while the user types or the cursor moves.
func (u *UI) resetBlink() {
	if u.blinkOff {
		u.blinkOff = false
		u.drawn = true
	}
	if !u.blinkAt.IsZero() {
		u.blinkAt = time.Now().Add(cursorBlinkInterval)
	}
}

// coalesce handles the events that follow a paint within quietMs of each
// other, for at most maxDelay, so that they are presented together.
//
// Output soon after input (echo, an editor's answer to a key) is
// presented at once instead: under ntw the wait made a typed character
// appear 6 ms later (7.9 ms against 1.8 ms from the key press), as the
// key's release, arriving within the wait, started it again.
//
// It waits without the session's lock, which the reader needs for every
// piece of output: a wake event only says that output was fed, and
// taking the lock for it made the main thread spin against the reader
// (5 to 6 % of the CPU time with many small writes, as the sgr and
// cursor benches had). The lock is taken only to handle other events.
func (u *UI) coalesce() (present, closed bool) {
	if time.Since(u.inputAt) < inputEcho {
		return false, false
	}
	deadline := time.Now().Add(maxDelay)
	u.t.Unlock()
	defer u.t.Lock()
	for time.Now().Before(deadline) {
		ev, got := u.p.Wait(quietMs)
		if !got {
			break
		}
		if u.p.Kind(ev) == EventWake {
			if u.takeOutput() {
				return present, true
			}
			continue
		}
		u.t.Lock()
		p, closed := u.drain(ev)
		u.t.Unlock()
		if closed {
			return present, true
		}
		present = present || p
	}
	return present, false
}

// drain handles ev and every other pending event, then notes the
// program's output. It reports whether the window must be presented
// again, and whether dtty must exit.
func (u *UI) drain(ev Event) (present, closed bool) {
	for ev != nil {
		kind := u.p.Kind(ev)
		if kind == EventQuit {
			return false, true
		}
		if kind != EventWake {
			// Input and window events see the screen as the terminal
			// has it now.
			if u.termDirty {
				u.TerminalChanged()
			}
			if u.p.Handle(ev) {
				present = true
			}
			if u.detach {
				return false, true
			}
		}
		var got bool
		if ev, got = u.p.Poll(); !got {
			break
		}
	}
	return present, u.takeOutput()
}

// takeOutput notes output the reader fed since the last call, to be
// synced and painted by Present, and reports whether the program has
// exited. It does not touch the terminal, so the lock need not be held.
func (u *UI) takeOutput() (closed bool) {
	fed, exited := u.t.TakeOutput()
	if fed && !u.gotOutput {
		u.gotOutput = true
		u.Mark("first program output")
	}
	if exited {
		return true
	}
	if fed {
		// Synced and painted by Present, once for the whole frame:
		// syncing here, after every read from the pty, painted a
		// scrolling screen several times per frame shown.
		u.termDirty = true
		u.drawn = true
	}
	return false
}

// TerminalChanged copies the terminal state into the screen, paints the
// rows that changed and applies the title.
func (u *UI) TerminalChanged() {
	u.termDirty = false
	oldCursor := u.scr.Cursor
	u.animate()
	var t time.Time
	if u.stats != nil {
		t = time.Now()
	}
	changed, err := u.t.Sync(u.scr)
	if u.stats != nil {
		u.stats.sync.Since(t)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty:", err)
		return
	}
	if c := u.scr.Cursor; c.Row != oldCursor.Row || c.Col != oldCursor.Col {
		u.resetBlink()
	}
	u.watchPassword()
	u.updateBlink()
	// The text under the pointer may have changed (scrolled, rewritten):
	// look for a link there again, as Alacritty does after each update.
	if u.findLink() {
		changed = true
	}
	u.updateTitle()
	// No toast: the user did not copy (decided 2026-12-10).
	if text, primary, ok := u.t.TakeClipboard(); ok {
		u.p.SetClipboard(text, primary)
	}
	// A bell, or a program that started waiting for the user (OSC 7501
	// blocked, done or error, or OSC 9;4 error), asks the window manager for attention.
	bell, attention := u.t.TakeBell(), u.t.TakeAttention()
	if (bell || attention) && !u.focused {
		u.p.Attention()
	}
	u.notify()
	if changed {
		// Painting reads only the screen: the reader may parse meanwhile.
		u.withoutTerm(u.p.PaintDirty)
		u.drawn = true
	}
}

// notify shows the desktop notification the program asked for (OSC 9,
// OSC 777), unless the user is looking at the window. It asks for
// attention as well: that is what is left without a notification server,
// and it tells which window it was.
func (u *UI) notify() {
	if n, ok := u.t.TakeNotification(); ok && !u.focused {
		u.p.Attention()
		u.p.Notify(n.Title, n.Body)
	}
}

// withoutTerm runs f with the session's lock released, so that the
// reader can feed the terminal meanwhile. f must not touch the terminal.
// Holding the lock while painting and presenting made the reader wait
// for 19 % of a bench run.
func (u *UI) withoutTerm(f func()) {
	u.t.Unlock()
	defer u.t.Lock()
	f()
}

// updateTitle sets the window title if the program changed it or its
// status records changed.
func (u *UI) updateTitle() {
	if title, ok := u.t.TakeTitle(); ok {
		u.p.SetTitle(title)
	}
}

// Present syncs the screen if the program wrote since, then shows the
// frame.
func (u *UI) Present() {
	if u.termDirty {
		u.TerminalChanged()
		u.drawn = false // painted now, presented below
	}
	// Presenting reads only the screen (images are copied into it), so
	// the reader may parse meanwhile.
	u.withoutTerm(u.p.Present)
}

// Focus handles the window gaining or losing the keyboard focus.
func (u *UI) Focus(focused bool) {
	// As Ghostty: a focus change shows the pointer; typing hides it
	// again.
	u.ShowPointer()
	u.focused = focused
	if !u.focused {
		u.preedit = paint.Preedit{} // the input method resets on focus loss
		u.pending = nil
	}
	u.t.Focus(u.focused)
	if u.focused {
		// The user has seen what finished or failed.
		u.t.StatusSeen()
		u.updateTitle()
	}
	u.updateBlink()
}

// minFrameInterval is the shortest time between two animation frames
// (libghostty asks for no less than a display refresh, 8 ms at 120 Hz).
const minFrameInterval = 8 * time.Millisecond

// animate moves animated images to their current frame and sets the
// timer for the next one.
func (u *UI) animate() {
	next, ok := u.t.Animate(time.Since(u.traceStart))
	if !ok {
		u.animAt = time.Time{}
		return
	}
	u.animAt = u.traceStart.Add(next)
	if soon := time.Now().Add(minFrameInterval); u.animAt.Before(soon) {
		u.animAt = soon
	}
}

package vt

import (
	ghostty "go.mitchellh.com/libghostty"
)

// MouseButton is a mouse button, or a wheel direction (reported to
// programs as buttons 4 to 7).
type MouseButton int

const (
	MouseNone MouseButton = iota
	MouseLeft
	MouseMiddle
	MouseRight
	WheelUp
	WheelDown
	WheelLeft
	WheelRight
)

func (b MouseButton) ghostty() ghostty.MouseButton {
	switch b {
	case MouseLeft:
		return ghostty.MouseButtonLeft
	case MouseMiddle:
		return ghostty.MouseButtonMiddle
	case MouseRight:
		return ghostty.MouseButtonRight
	case WheelUp:
		return ghostty.MouseButtonFour
	case WheelDown:
		return ghostty.MouseButtonFive
	case WheelLeft:
		return ghostty.MouseButtonSix
	case WheelRight:
		return ghostty.MouseButtonSeven
	}
	return ghostty.MouseButtonUnknown
}

// MouseAction is what happened to the button.
type MouseAction int

const (
	MousePress MouseAction = iota
	MouseRelease
	MouseMotion
)

// MouseEvent is a pointer event for the program.
type MouseEvent struct {
	Action MouseAction
	// Button is the button pressed or released, or for motion the
	// button held (MouseNone for none).
	Button MouseButton
	Mods   Mods
	// X and Y are the pointer position in pixels.
	X, Y float64
	// AnyPressed is whether any button is held, for motion events (the
	// button-event tracking mode reports motion only then).
	AnyPressed bool
}

// mouse holds libghostty's mouse encoder and a reusable event.
type mouse struct {
	enc *ghostty.MouseEncoder
	ev  *ghostty.MouseEvent
}

func newMouse() (*mouse, error) {
	m := &mouse{}
	var err error
	if m.enc, err = ghostty.NewMouseEncoder(); err != nil {
		return m, err
	}
	if m.ev, err = ghostty.NewMouseEvent(); err != nil {
		return m, err
	}
	// Motion within one cell is not reported again.
	return m, m.enc.SetTrackLastCell(true)
}

func (m *mouse) close() {
	m.ev.Close()
	m.enc.Close()
}

// MouseTracking reports whether the program asked for mouse events
// (modes 9, 1000, 1002, 1003). dtty then reports the mouse instead of
// selecting text, unless Shift is held.
func (vt *Terminal) MouseTracking() bool {
	on, err := vt.t.MouseTracking()
	return err == nil && on
}

// EncodeMouse returns the report of a mouse event for the program, in
// the tracking mode and format it asked for, or nil when that mode does
// not report this event.
func (vt *Terminal) EncodeMouse(e MouseEvent, g Geometry) ([]byte, error) {
	enc, ev := vt.mouse.enc, vt.mouse.ev
	if err := enc.SetFromTerminal(vt.t); err != nil {
		return nil, err
	}
	gw, gh := g.Cols*g.CellW, g.Rows*g.CellH
	if err := enc.SetSize(ghostty.MouseEncoderSize{
		ScreenWidth:   uint32(max(1, g.PixW)),
		ScreenHeight:  uint32(max(1, g.PixH)),
		CellWidth:     uint32(max(1, g.CellW)),
		CellHeight:    uint32(max(1, g.CellH)),
		PaddingRight:  uint32(max(0, g.PixW-gw)),
		PaddingBottom: uint32(max(0, g.PixH-gh)),
	}); err != nil {
		return nil, err
	}
	if err := enc.SetAnyButtonPressed(e.AnyPressed); err != nil {
		return nil, err
	}
	action := ghostty.MouseActionPress
	switch e.Action {
	case MouseRelease:
		action = ghostty.MouseActionRelease
	case MouseMotion:
		action = ghostty.MouseActionMotion
	}
	if err := ev.SetAction(action); err != nil {
		return nil, err
	}
	if e.Button == MouseNone {
		if err := ev.ClearButton(); err != nil {
			return nil, err
		}
	} else if err := ev.SetButton(e.Button.ghostty()); err != nil {
		return nil, err
	}
	if err := ev.SetMods(e.Mods); err != nil {
		return nil, err
	}
	if err := ev.SetPosition(ghostty.MousePosition{X: float32(e.X), Y: float32(e.Y)}); err != nil {
		return nil, err
	}
	return enc.Encode(ev)
}

// WheelSendsArrows reports whether the wheel should send arrow keys: on
// the alternate screen (a full-screen program such as less or Vim) that
// did not ask for mouse events, with alternate scroll mode (1007) on, as
// it is by default.
func (vt *Terminal) WheelSendsArrows() bool {
	scr, err := vt.t.ActiveScreen()
	if err != nil || scr != ghostty.ScreenAlternate {
		return false
	}
	on, err := vt.t.Mode(ghostty.ModeMouseAlternateScroll)
	return err == nil && on
}

// EncodeArrows returns n presses of the up (n < 0) or down (n > 0) arrow
// key, following the cursor key mode the program set.
func (vt *Terminal) EncodeArrows(n int) ([]byte, error) {
	k := ghostty.KeyArrowDown
	if n < 0 {
		k, n = ghostty.KeyArrowUp, -n
	}
	one, err := vt.EncodeKey(KeyEvent{Key: k})
	if err != nil || len(one) == 0 {
		return nil, err
	}
	out := make([]byte, 0, len(one)*n)
	for range n {
		out = append(out, one...)
	}
	return out, nil
}

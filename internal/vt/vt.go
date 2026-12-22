// Package vt is dtty's terminal state: libghostty-vt's Terminal, fed with
// what the program in the pty writes, and copied into a screen.Screen for
// drawing. It also turns keys, pastes and focus changes into the bytes
// the program expects, following the modes the program has set.
//
// A Terminal is not safe for concurrent use: package session guards it
// with a lock.
package vt

import (
	"fmt"
	"io"
	"os"

	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/status"
)

// Options configure New.
type Options struct {
	Cols, Rows int
	// Out receives the terminal's replies to queries (device attributes,
	// cursor position and so on): the pty.
	Out io.Writer
	// TermName is the $TERM given to the program, reported to XTGETTCAP.
	TermName string
	// Scrollback is the maximum number of scrollback lines.
	Scrollback uint
	// Colors are the default colors, from the configuration file.
	Colors Colors
	// CursorStyle is the default cursor shape (DECSCUSR 0 returns to it),
	// or nil for libghostty's default, a block.
	CursorStyle *screen.CursorShape
	// CursorBlink is whether the cursor blinks by default (DECSCUSR 0
	// returns to it), or nil for libghostty's default, steady.
	CursorBlink *bool
	// Selection are the colors of selected text.
	Selection SelectionColors
}

// SelectionColors are the colors of selected cells. A nil color swaps
// the cell's foreground and background instead, as Ghostty does by
// default.
type SelectionColors struct {
	Foreground, Background *screen.Color
}

// Colors are default colors. A nil color keeps libghostty's default.
// The program can change them (OSC 4, 10, 11, 12) and reset them back
// to these (OSC 104, 110, 111, 112).
type Colors struct {
	Foreground, Background, Cursor *screen.Color
	// Palette replaces palette entries from index 0 (at most 256).
	Palette []screen.Color
}

// Terminal is the terminal state.
type Terminal struct {
	t   *ghostty.Terminal
	rs  *ghostty.RenderState
	ri  *ghostty.RenderStateRowIterator
	rc  *ghostty.RenderStateRowCells
	enc *ghostty.KeyEncoder
	kev *ghostty.KeyEvent
	out io.Writer

	sel      *selection
	mouse    *mouse
	selColor SelectionColors

	titleChanged bool
	bell         bool
	clip         *clipWrite
	notification *Notification
	notifyLimit  notifyLimit

	// status are the OSC 7501 program status records and the OSC 9;4
	// progress (see status.go);
	// statusChanged is set when they change, attention when a program
	// starts needing the user.
	status        status.Table
	statusChanged bool
	attention     bool

	// Scratch for readRow: the cells of a row as C reads them, and
	// their text.
	cells cellBuf
	text  []byte

	// Images (see images.go). imgIt is nil when libghostty was built
	// without the Kitty graphics protocol.
	imgIt        *ghostty.RenderStateImageIterator
	bitmaps      map[bitmapKey]*screen.Bitmap
	imgGen       uint64 // ImagePlacementsGeneration of s.Images
	imgSynced    bool   // imgGen is valid
	cellW, cellH int
}

// New creates a terminal of the given size.
func New(opt Options) (*Terminal, error) {
	vt := &Terminal{out: opt.Out, selColor: opt.Selection}
	if err := vt.init(opt); err != nil {
		vt.Close()
		return nil, err
	}
	if err := vt.setupImages(); err != nil {
		// A libghostty built without Kitty graphics: run without images.
		fmt.Fprintln(os.Stderr, "dtty: images disabled:", err)
		if vt.imgIt != nil {
			vt.imgIt.Close()
			vt.imgIt = nil
		}
	}
	return vt, nil
}

// init creates the libghostty objects and sets the defaults. After an
// error, Close frees what was created.
func (vt *Terminal) init(opt Options) error {
	opts := []ghostty.TerminalOption{
		ghostty.WithSize(uint16(opt.Cols), uint16(opt.Rows)),
		ghostty.WithMaxScrollbackLines(opt.Scrollback),
		ghostty.WithWritePty(func(_ *ghostty.Terminal, data []byte) {
			if vt.out != nil {
				vt.out.Write(data)
			}
		}),
		ghostty.WithTitleChanged(func(*ghostty.Terminal) { vt.titleChanged = true }),
		ghostty.WithBell(func(*ghostty.Terminal) { vt.bell = true }),
		ghostty.WithClipboardWrite(vt.clipboardWrite),
		ghostty.WithXtversion(func(*ghostty.Terminal) string { return "dtty" }),
		ghostty.WithProgramStatus(vt.programStatus),
		ghostty.WithProgressReport(vt.progressReport),
		ghostty.WithDesktopNotification(vt.desktopNotification),
		ghostty.WithSemanticPrompt(vt.semanticPrompt),
	}
	if opt.TermName != "" {
		opts = append(opts, ghostty.WithTerminfoName(opt.TermName))
	}
	var err error
	if vt.t, err = ghostty.NewTerminal(opts...); err != nil {
		return err
	}
	if vt.rs, err = ghostty.NewRenderState(); err != nil {
		return err
	}
	if vt.ri, err = ghostty.NewRenderStateRowIterator(); err != nil {
		return err
	}
	if vt.rc, err = ghostty.NewRenderStateRowCells(); err != nil {
		return err
	}
	if vt.enc, err = ghostty.NewKeyEncoder(); err != nil {
		return err
	}
	if vt.kev, err = ghostty.NewKeyEvent(); err != nil {
		return err
	}
	if vt.sel, err = newSelection(); err != nil {
		return err
	}
	if vt.mouse, err = newMouse(); err != nil {
		return err
	}
	if err := vt.setColors(opt.Colors); err != nil {
		return err
	}
	if opt.CursorStyle != nil {
		st := ghosttyCursorStyle(*opt.CursorStyle)
		if err := vt.t.SetDefaultCursorStyle(&st); err != nil {
			return err
		}
	}
	if opt.CursorBlink != nil {
		return vt.t.SetDefaultCursorBlink(opt.CursorBlink)
	}
	return nil
}

func toRGB(c screen.Color) ghostty.ColorRGB {
	r, g, b := c.RGB()
	return ghostty.ColorRGB{R: r, G: g, B: b}
}

// setColors sets the default colors.
func (vt *Terminal) setColors(c Colors) error {
	for _, s := range []struct {
		c   *screen.Color
		set func(*ghostty.ColorRGB) error
	}{
		{c.Foreground, vt.t.SetColorForeground},
		{c.Background, vt.t.SetColorBackground},
		{c.Cursor, vt.t.SetColorCursor},
	} {
		if s.c == nil {
			continue
		}
		rgb := toRGB(*s.c)
		if err := s.set(&rgb); err != nil {
			return err
		}
	}
	if len(c.Palette) == 0 {
		return nil
	}
	p := ghostty.DefaultPalette()
	for i, col := range c.Palette[:min(len(c.Palette), len(p))] {
		p[i] = toRGB(col)
	}
	return vt.t.SetColorPalette(&p)
}

// Close frees the terminal.
func (vt *Terminal) Close() {
	if vt.sel != nil {
		vt.sel.close(vt.t)
	}
	if vt.mouse != nil {
		vt.mouse.close()
	}
	if vt.imgIt != nil {
		vt.imgIt.Close()
	}
	if vt.kev != nil {
		vt.kev.Close()
	}
	if vt.enc != nil {
		vt.enc.Close()
	}
	if vt.rc != nil {
		vt.rc.Close()
	}
	if vt.ri != nil {
		vt.ri.Close()
	}
	if vt.rs != nil {
		vt.rs.Close()
	}
	if vt.t != nil {
		vt.t.Close()
	}
}

// Write feeds output of the program to the terminal. It never fails.
func (vt *Terminal) Write(p []byte) (int, error) {
	vt.t.VTWrite(p)
	return len(p), nil
}

// Resize changes the grid size. cellW and cellH are the cell size in
// pixels, for programs that ask for it and for placing images.
func (vt *Terminal) Resize(cols, rows, cellW, cellH int) error {
	if cellW != vt.cellW || cellH != vt.cellH {
		vt.cellW, vt.cellH = cellW, cellH
		vt.imgSynced = false // the same placements move to other pixels
	}
	return vt.t.Resize(uint16(max(1, cols)), uint16(max(1, rows)), uint32(cellW), uint32(cellH))
}

// TakeTitle returns the window title, and whether it changed since the
// last call: the title the program set ("dtty" before it sets one),
// after the state of the program status records or the progress, such as
// "[blocked: permission] title".
func (vt *Terminal) TakeTitle() (string, bool) {
	if !vt.titleChanged && !vt.statusChanged {
		return "", false
	}
	vt.titleChanged, vt.statusChanged = false, false
	return vt.status.Prefix() + vt.programTitle(), true
}

// programTitle is the title the program set, "dtty" before it sets one.
func (vt *Terminal) programTitle() string {
	if t, err := vt.t.Title(); err == nil && t != "" {
		return t
	}
	return defaultTitle
}

// TakeBell reports whether the program rang the bell since the last call.
func (vt *Terminal) TakeBell() bool {
	b := vt.bell
	vt.bell = false
	return b
}

// Scroll moves the viewport by delta rows into the scrollback (negative:
// up, towards older lines).
func (vt *Terminal) Scroll(delta int) { vt.t.ScrollViewportDelta(delta) }

// ScrollPrompt moves the viewport by n shell prompts (negative: up, to
// older ones), so that the prompt is its first row. Prompts are the rows
// the shell marked with OSC 133. Without one in that direction the
// viewport stays; a prompt on the active screen shows the active screen.
func (vt *Terminal) ScrollPrompt(n int) { vt.t.ScrollViewportPrompt(n) }

// AltScreen reports whether the alternate screen is shown: a full-screen
// program such as Vim or less runs. It has no scrollback.
func (vt *Terminal) AltScreen() bool {
	scr, err := vt.t.ActiveScreen()
	return err == nil && scr == ghostty.ScreenAlternate
}

// ScrollToBottom shows the active screen again.
func (vt *Terminal) ScrollToBottom() { vt.t.ScrollViewportBottom() }

func rgb(c ghostty.ColorRGB) screen.Color {
	return screen.Color(c.R)<<16 | screen.Color(c.G)<<8 | screen.Color(c.B)
}

func ghosttyCursorStyle(s screen.CursorShape) ghostty.CursorStyle {
	switch s {
	case screen.CursorBar:
		return ghostty.CursorStyleBar
	case screen.CursorUnderline:
		return ghostty.CursorStyleUnderline
	case screen.CursorBlockHollow:
		return ghostty.CursorStyleBlockHollow
	}
	return ghostty.CursorStyleBlock
}

func cursorShape(s ghostty.CursorStyle) screen.CursorShape {
	switch s {
	case ghostty.CursorStyleBar:
		return screen.CursorBar
	case ghostty.CursorStyleUnderline:
		return screen.CursorUnderline
	case ghostty.CursorStyleBlockHollow:
		return screen.CursorBlockHollow
	}
	return screen.CursorBlock
}

// Sync copies the terminal's visible state into s: the rows that changed
// since the last Sync (all rows when the size or the default colors
// changed), the cursor, the default colors and the images. s is resized to the
// terminal's size. It reports whether anything must be drawn again.
func (vt *Terminal) Sync(s *screen.Screen) (bool, error) {
	if err := vt.rs.Update(vt.t); err != nil {
		return false, err
	}
	dirty, err := vt.rs.Dirty()
	if err != nil {
		return false, err
	}
	colors, err := vt.rs.Colors()
	if err != nil {
		return false, err
	}
	cols, err := vt.rs.Cols()
	if err != nil {
		return false, err
	}
	rows, err := vt.rs.Rows()
	if err != nil {
		return false, err
	}
	full := dirty == ghostty.RenderStateDirtyFull || vt.sel.changed
	vt.sel.changed = false
	if int(cols) != s.Width || int(rows) != s.Height {
		s.Resize(int(cols), int(rows))
		full = true
	}
	fg, bg := rgb(colors.Foreground), rgb(colors.Background)
	if fg != s.DefaultFG || bg != s.DefaultBG {
		s.DefaultFG, s.DefaultBG = fg, bg
		full = true
	}
	if full {
		s.MarkAllDirty()
	}

	cur, err := vt.rs.Cursor()
	if err != nil {
		return false, err
	}
	old := s.Cursor
	s.Cursor = screen.Cursor{
		Row:      int(cur.ViewportY),
		Col:      int(cur.ViewportX),
		Visible:  cur.Visible && cur.ViewportHasValue,
		Shape:    cursorShape(cur.VisualStyle),
		Blink:    cur.Blinking,
		Color:    rgb(colors.Cursor),
		HasColor: colors.CursorHasValue,
	}
	if !s.Cursor.Visible {
		s.Cursor.Row, s.Cursor.Col = 0, 0
	}
	changed := full || dirty != ghostty.RenderStateDirtyFalse || s.Cursor != old

	if dirty != ghostty.RenderStateDirtyFalse || full {
		if err := vt.syncRows(s, full, &colors.Palette); err != nil {
			return false, err
		}
	}
	imgChanged, err := vt.syncImages(s, false)
	if err != nil {
		return false, err
	}
	if err := vt.rs.SetDirty(ghostty.RenderStateDirtyFalse); err != nil {
		return false, err
	}
	return changed || imgChanged, nil
}

func (vt *Terminal) syncRows(s *screen.Screen, full bool, pal *ghostty.Palette) error {
	if err := vt.rs.RowIterator(vt.ri); err != nil {
		return err
	}
	for y := 0; vt.ri.Next() && y < s.Height; y++ {
		d, err := vt.ri.Dirty()
		if err != nil {
			return err
		}
		if !d && !full {
			continue
		}
		sel, err := vt.ri.Selection()
		if err != nil {
			return err
		}
		row := s.Row(y)
		n, err := vt.readRow(row, s, pal)
		if err != nil {
			return err
		}
		if sel != nil {
			for x := int(sel.StartX); x <= int(sel.EndX) && x < n; x++ {
				vt.selected(&row[x])
			}
		}
		s.MarkDirty(y)
		if err := vt.ri.SetDirty(false); err != nil {
			return err
		}
	}
	return nil
}

// selected gives a selected cell the selection colors.
func (vt *Terminal) selected(c *screen.Cell) {
	fg, bg := c.BG, c.FG
	if vt.selColor.Foreground != nil {
		fg = *vt.selColor.Foreground
	}
	if vt.selColor.Background != nil {
		bg = *vt.selColor.Background
	}
	c.FG, c.BG, c.Faint = fg, bg, false
}

func underline(u ghostty.SGRUnderline) screen.Underline {
	switch u {
	case ghostty.UnderlineSingle:
		return screen.UnderlineSingle
	case ghostty.UnderlineDouble:
		return screen.UnderlineDouble
	case ghostty.UnderlineCurly:
		return screen.UnderlineCurly
	case ghostty.UnderlineDotted:
		return screen.UnderlineDotted
	case ghostty.UnderlineDashed:
		return screen.UnderlineDashed
	}
	return screen.UnderlineNone
}

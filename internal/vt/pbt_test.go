package vt

import (
	"bytes"
	"testing"

	"go.ymotongpoo.com/pbt"

	"github.com/Shougo/dtty/internal/screen"
)

// seqPieces are pieces of control sequences. Uniformly random bytes
// almost never form a sequence the parser acts on, so the input mixes
// random bytes with these, and the pieces combine into cursor movement,
// scrolling regions, modes, OSC strings and so on.
var seqPieces = []string{
	"\x1b", "\x1b[", "\x1b]", "\x1bP", "\x1b_", "\x1b\\", "\x07", "\x9b",
	"[", "?", ">", "=", ";", ":", "0", "1", "9", "65535", "999999999",
	"A", "B", "C", "D", "E", "F", "G", "H", "J", "K", "L", "M", "P", "S", "T",
	"X", "@", "`", "b", "d", "f", "h", "l", "m", "r", "s", "u", "q", "t", "n",
	"\x1b7", "\x1b8", "\x1bD", "\x1bE", "\x1bM", "\x1bc", "\x1b#8",
	"\x1b[?1049h", "\x1b[?1049l", "\x1b[?6h", "\x1b[?7l", "\x1b[?69h",
	"\x1b[2;3r", "\x1b[5;2s", "\r", "\n", "\b", "\t", "\x0b", "\x0c",
	"x", "漢", "́", "\U0001F600", "\xe6", "\xbc",
}

// pieceGen draws one chunk the program writes: random bytes or a piece
// of a control sequence.
func pieceGen() pbt.Gen[[]byte] {
	return pbt.Frequency(
		pbt.W(1, pbt.BytesN(1, 8)),
		pbt.W(3, pbt.Map(pbt.SampledFrom(seqPieces), func(s string) []byte { return []byte(s) })),
	)
}

// TestWriteAnyBytes feeds arbitrary output to a terminal of arbitrary
// size, one Write per chunk as a pty read would hand it over, and
// checks that nothing panics and the cursor stays on the screen.
// A crash inside libghostty (C/Zig) is not a Go panic: it ends the
// test binary instead of being shrunk.
func TestWriteAnyBytes(t *testing.T) {
	pbt.Check(t, func(pt *pbt.T) {
		cols := pbt.IntRange(1, 40).Draw(pt, "cols")
		rows := pbt.IntRange(1, 10).Draw(pt, "rows")
		chunks := pbt.SliceOf(pieceGen()).Draw(pt, "chunks")

		var out bytes.Buffer
		vt, err := New(Options{Cols: cols, Rows: rows, Out: &out, TermName: "xterm-ghostty"})
		if err != nil {
			pt.Fatal(err)
		}
		defer vt.Close()
		s := screen.New(1, 1)
		for i, c := range chunks {
			vt.Write(c)
			x, err := vt.t.CursorX()
			if err != nil {
				pt.Fatal(err)
			}
			y, err := vt.t.CursorY()
			if err != nil {
				pt.Fatal(err)
			}
			if int(x) >= cols || int(y) >= rows {
				pt.Fatalf("after chunk %d: cursor (x %d, y %d) outside %dx%d", i, x, y, cols, rows)
			}
		}
		if _, err := vt.Sync(s); err != nil {
			pt.Fatal(err)
		}
		if s.Width != cols || s.Height != rows {
			pt.Fatalf("screen %dx%d, want %dx%d", s.Width, s.Height, cols, rows)
		}
		if c := s.Cursor; c.Col < 0 || c.Col >= cols || c.Row < 0 || c.Row >= rows {
			pt.Fatalf("synced cursor %+v outside %dx%d", c, cols, rows)
		}
	})
}

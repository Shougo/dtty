package font

import "math"

// Box drawing characters, block elements and the Powerline separators are
// drawn without a font, like braille patterns: they must meet their
// neighbours at the edges of the cell, and a font draws them for its own
// line height. Its lines then leave gaps between rows, or end at another
// height than the corners once a glyph is fitted into the cell. Drawn for
// the cell, they join in any font and with any font.linespace.

// The strokes of an arm of a box drawing character.
const (
	noArm = '0' + iota
	light
	heavy
	double
)

// boxArms are the strokes from the middle of the cell up, right, down and
// left, for each character from U+2500. "" is a character that is not made
// of such arms: dashes, arcs and diagonals.
var boxArms = [0x80]string{
	"0101", "0202", "1010", "2020", "", "", "", "", // U+2500
	"", "", "", "", "0110", "0210", "0120", "0220", // U+2508
	"0011", "0012", "0021", "0022", "1100", "1200", "2100", "2200", // U+2510
	"1001", "1002", "2001", "2002", "1110", "1210", "2110", "1120", // U+2518
	"2120", "2210", "1220", "2220", "1011", "1012", "2011", "1021", // U+2520
	"2021", "2012", "1022", "2022", "0111", "0112", "0211", "0212", // U+2528
	"0121", "0122", "0221", "0222", "1101", "1102", "1201", "1202", // U+2530
	"2101", "2102", "2201", "2202", "1111", "1112", "1211", "1212", // U+2538
	"2111", "1121", "2121", "2112", "2211", "1122", "1221", "2212", // U+2540
	"1222", "2122", "2221", "2222", "", "", "", "", // U+2548
	"0303", "3030", "0310", "0130", "0330", "0013", "0031", "0033", // U+2550
	"1300", "3100", "3300", "1003", "3001", "3003", "1310", "3130", // U+2558
	"3330", "1013", "3031", "3033", "0313", "0131", "0333", "1303", // U+2560
	"3101", "3303", "1313", "3131", "3333", "", "", "", // U+2568
	"", "", "", "", "0001", "1000", "0100", "0010", // U+2570
	"0002", "2000", "0200", "0020", "0201", "1020", "0102", "2010", // U+2578
}

// box draws r without a font in a cell w pixels wide, or returns nil if r
// is not one of the characters drawn here.
func (s *Set) box(r rune, w int) *Glyph {
	// As thick as an underline, but leave room beside a double line.
	t := max(1, min(s.CellH/16, s.CellW/5))
	b := &boxCanvas{newCanvas(w, s.CellH), t}
	switch {
	case r >= 0x2500 && r <= 0x257F:
		b.line(r)
	case r >= 0x2580 && r <= 0x259F:
		b.block(r)
	case r >= 0xE0B0 && r <= 0xE0BF:
		b.powerline(r)
	default:
		return nil
	}
	return b.trim()
}

// boxCanvas is a cell to draw lines t pixels thick in.
type boxCanvas struct {
	*canvas
	t int
}

// rect fills the pixels from x0, y0 up to but not including x1, y1.
func (b *boxCanvas) rect(x0, y0, x1, y1 int, alpha byte) {
	for y := max(0, y0); y < min(y1, b.h); y++ {
		for x := max(0, x0); x < min(x1, b.w); x++ {
			b.pix[y*b.w+x] = alpha
		}
	}
}

// shape fills the area where in is true, antialiased. x and y are in
// pixels from the top left of the cell.
func (b *boxCanvas) shape(in func(x, y float64) bool) {
	const n = 8
	for y := range b.h {
		for x := range b.w {
			hits := 0
			for i := range n * n {
				if in(float64(x)+(float64(i%n)+0.5)/n, float64(y)+(float64(i/n)+0.5)/n) {
					hits++
				}
			}
			if hits > 0 {
				b.pix[y*b.w+x] = byte(hits * 255 / (n * n))
			}
		}
	}
}

// stroke draws a line from x0, y0 to x1, y1.
func (b *boxCanvas) stroke(x0, y0, x1, y1 float64) {
	dx, dy, half := x1-x0, y1-y0, float64(b.t)/2
	b.shape(func(x, y float64) bool {
		return math.Abs((x-x0)*dy-(y-y0)*dx) <= half*math.Hypot(dx, dy)
	})
}

// line draws a character from U+2500 to U+257F.
func (b *boxCanvas) line(r rune) {
	switch {
	case r >= 0x2504 && r <= 0x250B:
		b.dashes(int(r-0x2504)/4+3, r&2 != 0, r&1 != 0)
	case r >= 0x254C && r <= 0x254F:
		b.dashes(2, r&2 != 0, r&1 != 0)
	case r >= 0x256D && r <= 0x2570:
		// ╭ ╮ ╯ ╰
		b.arc(r == 0x256D || r == 0x2570, r <= 0x256E)
	case r >= 0x2571 && r <= 0x2573:
		w, h := float64(b.w), float64(b.h)
		if r != 0x2572 {
			b.stroke(0, h, w, 0)
		}
		if r == 0x2573 {
			up := append([]byte(nil), b.pix...)
			b.stroke(0, 0, w, h)
			for i, a := range up {
				b.pix[i] = max(b.pix[i], a)
			}
		} else if r == 0x2572 {
			b.stroke(0, 0, w, h)
		}
	default:
		a := boxArms[r-0x2500]
		b.arm(false, false, a[0], a[2], a[3], a[1])
		b.arm(false, true, a[2], a[0], a[3], a[1])
		b.arm(true, false, a[3], a[1], a[0], a[2])
		b.arm(true, true, a[1], a[3], a[0], a[2])
	}
}

// dashes draws n dashes of a dashed line, with half a gap at both ends so
// that they stay even over neighbouring cells.
func (b *boxCanvas) dashes(n int, vertical, thick bool) {
	long, across, t := b.w, b.h, b.t
	if vertical {
		long, across = b.h, b.w
	}
	if thick {
		t *= 2
	}
	gap := max(1, long/n/3)
	at := (across - t) / 2
	for i := range n {
		lo, hi := i*long/n+gap/2, (i+1)*long/n-(gap-gap/2)
		b.along(!vertical, lo, hi, at, t)
	}
}

// along fills the part from lo to hi of a line t pixels thick that begins
// at pixel at across it.
func (b *boxCanvas) along(horizontal bool, lo, hi, at, t int) {
	if horizontal {
		b.rect(lo, at, hi, at+t, 255)
	} else {
		b.rect(at, lo, at+t, hi, 255)
	}
}

// arm draws the line from one edge of the cell to the middle: the top or
// left edge, or with far the bottom or right one. opposite is the arm that
// continues it, before and after are those that cross it, on its left and
// right (above and below a horizontal one).
func (b *boxCanvas) arm(horizontal, far bool, kind, opposite, before, after byte) {
	if kind == noArm {
		return
	}
	long, across := b.h, b.w
	if horizontal {
		long, across = b.w, b.h
	}
	// draw fills one stroke up to end, a distance from this arm's edge.
	draw := func(at, t, end int) {
		if far {
			b.along(horizontal, long-end, long, at, t)
		} else {
			b.along(horizontal, 0, end, at, t)
		}
	}
	// upTo is the distance from this arm's edge that covers the first
	// pixels of a crossing line of size pixels in the middle of the cell.
	upTo := func(size, first int) int {
		lo := (long - size) / 2
		if far {
			lo = long - lo - size
		}
		return lo + first
	}
	t := b.t
	middle := long / 2
	if far {
		middle = long - middle
	}
	nearRail, farRail := upTo(3*t, t), upTo(3*t, 3*t)
	crossing := max(before, after)

	if kind != double {
		if kind == heavy {
			t *= 2
		}
		end := middle
		switch {
		case crossing == heavy:
			end = upTo(2*b.t, 2*b.t)
		case crossing == light:
			end = upTo(b.t, b.t)
		case crossing == double && opposite == noArm && before == after:
			end = nearRail // ╧
		case crossing == double && opposite == noArm:
			end = farRail // ╘
		}
		draw((across-t)/2, t, end)
		return
	}
	// Each of the two rails ends where it meets the arm on its side, or
	// goes around the corner.
	for i, side := range [2]byte{before, after} {
		end := middle
		switch {
		case side == double:
			end = nearRail
		case crossing == light:
			end = upTo(t, t)
		case crossing == double && opposite == noArm:
			end = farRail
		}
		draw((across-3*t)/2+2*t*i, t, end)
	}
}

// arc draws a rounded corner that opens to the right or left, and down or
// up. Its ends lie on the lines of ─ and │.
func (b *boxCanvas) arc(right, down bool) {
	half := float64(b.t) / 2
	cx, cy := float64((b.w-b.t)/2)+half, float64((b.h-b.t)/2)+half
	// The last pixel is straight, to join the line in the next cell.
	r := min(cx, cy, float64(b.w)-cx, float64(b.h)-cy) - 1
	b.shape(func(x, y float64) bool {
		dx, dy := x-cx, y-cy
		if !right {
			dx = -dx
		}
		if !down {
			dy = -dy
		}
		switch {
		case dx > r:
			return math.Abs(dy) <= half
		case dy > r:
			return math.Abs(dx) <= half
		}
		return math.Abs(math.Hypot(dx-r, dy-r)-r) <= half
	})
}

// block draws a character from U+2580 to U+259F.
func (b *boxCanvas) block(r rune) {
	w, h := b.w, b.h
	// Eighths, rounded so that the parts of a cell add up to the cell.
	x := func(n int) int { return (n*w + 4) / 8 }
	y := func(n int) int { return (n*h + 4) / 8 }
	n := int(r - 0x2580)
	switch {
	case r == 0x2580:
		b.rect(0, 0, w, y(4), 255)
	case r <= 0x2588:
		b.rect(0, y(8-n), w, h, 255)
	case r <= 0x258F:
		b.rect(0, 0, x(16-n), h, 255)
	case r == 0x2590:
		b.rect(x(4), 0, w, h, 255)
	case r <= 0x2593:
		b.rect(0, 0, w, h, byte(64*(n-0x10)))
	case r == 0x2594:
		b.rect(0, 0, w, y(1), 255)
	case r == 0x2595:
		b.rect(x(7), 0, w, h, 255)
	default:
		// Quadrants: upper left, upper right, lower left, lower right.
		q := [...]string{"0010", "0001", "1000", "1011", "1001", "1110", "1101", "0100", "0110", "0111"}[n-0x16]
		for i := range q {
			if q[i] == '1' {
				b.rect(x(i%2*4), y(i/2*4), x(i%2*4+4), y(i/2*4+4), 255)
			}
		}
	}
}

// powerline draws a character from U+E0B0 to U+E0BF.
func (b *boxCanvas) powerline(r rune) {
	w, h, t := float64(b.w), float64(b.h), float64(b.t)
	switch r {
	case 0xE0B9, 0xE0BF:
		b.stroke(0, 0, w, h)
		return
	case 0xE0BB, 0xE0BD:
		b.stroke(0, h, w, 0)
		return
	}
	// The shapes that point right or lie in the left corners; the others
	// are their mirror images.
	mirror := r == 0xE0B2 || r == 0xE0B3 || r == 0xE0B6 || r == 0xE0B7 || r == 0xE0BA || r == 0xE0BE
	b.shape(func(x, y float64) bool {
		if mirror {
			x = w - x
		}
		fromMiddle := math.Abs(2*y/h - 1) // 0 in the middle row, 1 at the top and bottom
		switch r {
		case 0xE0B0, 0xE0B2:
			return x <= w*(1-fromMiddle)
		case 0xE0B1, 0xE0B3:
			// Two lines, t thick, that meet at the edge.
			edge := w * (1 - fromMiddle)
			return x <= edge && x >= edge-t*math.Hypot(w, h/2)/(h/2)
		case 0xE0B4, 0xE0B6:
			return math.Hypot(x/w, fromMiddle) <= 1
		case 0xE0B5, 0xE0B7:
			return math.Hypot(x/w, fromMiddle) <= 1 &&
				math.Hypot(x/(w-t), (y-h/2)/(h/2-t)) >= 1
		case 0xE0B8, 0xE0BA:
			return y/h >= x/w
		default: // 0xE0BC, 0xE0BE
			return y/h <= 1-x/w
		}
	})
}

package vt

/*
#include <ghostty/vt.h>

// dtty_cell is one cell as dtty_read_row reads it.
typedef struct {
	GhosttyStyle style;     // valid when DTTY_CELL_STYLED is set
	GhosttyColorRgb fg, bg; // valid when DTTY_CELL_FG / DTTY_CELL_BG is set
	uint8_t flags;
	uint8_t width;          // GhosttyCellWide
	uint16_t text_len;      // bytes of UTF-8 text at text_off
	uint32_t text_off;
} dtty_cell;

enum {
	DTTY_CELL_FG = 1,
	DTTY_CELL_BG = 2,
	DTTY_CELL_STYLED = 4,
};

typedef struct {
	GhosttyResult result;
	uint16_t n;    // cells read
	size_t needed; // with GHOSTTY_OUT_OF_SPACE: text bytes the row needs at least
} dtty_row_result;

// dtty_read_row reads up to max cells of the row the iterator is on into
// out, and their text into text, in one call from Go. Reading a cell
// takes about eight libghostty calls, which cost little from C but a cgo
// transition each from Go.
//
// If the text does not fit in cap bytes, it returns GHOSTTY_OUT_OF_SPACE
// and a size to grow text to, and the caller reads the row again.
static dtty_row_result dtty_read_row(
	GhosttyRenderStateRowIterator rows,
	GhosttyRenderStateRowCells cells,
	dtty_cell* out,
	uint16_t max,
	uint8_t* text,
	size_t cap
) {
	dtty_row_result res = {.result = GHOSTTY_SUCCESS};
	GhosttyResult r = ghostty_render_state_row_get(
		rows, GHOSTTY_RENDER_STATE_ROW_DATA_CELLS, &cells);
	if (r != GHOSTTY_SUCCESS) {
		res.result = r;
		return res;
	}
	size_t len = 0;
	while (res.n < max && ghostty_render_state_row_cells_next(cells)) {
		dtty_cell* c = &out[res.n];
		c->flags = 0;

		GhosttyBuffer buf = {
			.ptr = len < cap ? text + len : NULL,
			.cap = len < cap ? cap - len : 0,
			.len = 0,
		};
		r = ghostty_render_state_row_cells_get(
			cells, GHOSTTY_RENDER_STATE_ROW_CELLS_DATA_GRAPHEMES_UTF8, &buf);
		if (r == GHOSTTY_OUT_OF_SPACE) {
			// Room for this cell's text and four bytes for each
			// cell left.
			res.result = r;
			res.needed = len + buf.len + (size_t)(max - res.n) * 4;
			return res;
		}
		if (r != GHOSTTY_SUCCESS) {
			res.result = r;
			return res;
		}
		c->text_off = (uint32_t)len;
		c->text_len = (uint16_t)buf.len;
		len += buf.len;

		GhosttyCell raw;
		r = ghostty_render_state_row_cells_get(
			cells, GHOSTTY_RENDER_STATE_ROW_CELLS_DATA_RAW, &raw);
		if (r != GHOSTTY_SUCCESS) {
			res.result = r;
			return res;
		}
		GhosttyCellWide wide = GHOSTTY_CELL_WIDE_NARROW;
		r = ghostty_cell_get(raw, GHOSTTY_CELL_DATA_WIDE, &wide);
		if (r != GHOSTTY_SUCCESS) {
			res.result = r;
			return res;
		}
		c->width = (uint8_t)wide;

		r = ghostty_render_state_row_cells_get(
			cells, GHOSTTY_RENDER_STATE_ROW_CELLS_DATA_FG_COLOR, &c->fg);
		if (r == GHOSTTY_SUCCESS) {
			c->flags |= DTTY_CELL_FG;
		} else if (r != GHOSTTY_NO_VALUE) {
			res.result = r;
			return res;
		}
		r = ghostty_render_state_row_cells_get(
			cells, GHOSTTY_RENDER_STATE_ROW_CELLS_DATA_BG_COLOR, &c->bg);
		if (r == GHOSTTY_SUCCESS) {
			c->flags |= DTTY_CELL_BG;
		} else if (r != GHOSTTY_NO_VALUE) {
			res.result = r;
			return res;
		}

		bool styled = false;
		r = ghostty_render_state_row_cells_get(
			cells, GHOSTTY_RENDER_STATE_ROW_CELLS_DATA_HAS_STYLING, &styled);
		if (r != GHOSTTY_SUCCESS) {
			res.result = r;
			return res;
		}
		if (styled) {
			r = ghostty_render_state_row_cells_get(
				cells, GHOSTTY_RENDER_STATE_ROW_CELLS_DATA_STYLE, &c->style);
			if (r != GHOSTTY_SUCCESS) {
				res.result = r;
				return res;
			}
			c->flags |= DTTY_CELL_STYLED;
		}
		res.n++;
	}
	return res;
}
*/
import "C"

import (
	"unsafe"

	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/screen"
)

// go-libghostty keeps the C handle as the only field of its iterator
// types and does not export it. These fail to compile if a field is
// added, so that a go-libghostty update cannot make the casts in
// rowHandles read something else.
var (
	_ = [1]struct{}{}[unsafe.Sizeof(ghostty.RenderStateRowIterator{})-unsafe.Sizeof(C.GhosttyRenderStateRowIterator(nil))]
	_ = [1]struct{}{}[unsafe.Sizeof(ghostty.RenderStateRowCells{})-unsafe.Sizeof(C.GhosttyRenderStateRowCells(nil))]
)

// cellBuf is the scratch row readRow hands to C.
type cellBuf []C.dtty_cell

// rowHandles returns the C handles of vt.ri and vt.rc.
func (vt *Terminal) rowHandles() (C.GhosttyRenderStateRowIterator, C.GhosttyRenderStateRowCells) {
	return *(*C.GhosttyRenderStateRowIterator)(unsafe.Pointer(vt.ri)),
		*(*C.GhosttyRenderStateRowCells)(unsafe.Pointer(vt.rc))
}

// readRow reads the row vt.ri is on into row, with one cgo call for the
// whole row instead of about eight for each cell. It returns the number
// of cells read; cells past the end of the terminal's row are left as
// they are.
func (vt *Terminal) readRow(row []screen.Cell, s *screen.Screen, pal *ghostty.Palette) (int, error) {
	if len(row) == 0 {
		return 0, nil
	}
	n := min(len(row), 0xffff)
	if len(vt.cells) < n {
		vt.cells = make(cellBuf, n)
	}
	if cap(vt.text) < n*4 {
		vt.text = make([]byte, n*4)
	}
	ri, rc := vt.rowHandles()
	var res C.dtty_row_result
	for {
		text := vt.text[:cap(vt.text)]
		res = C.dtty_read_row(ri, rc, &vt.cells[0], C.uint16_t(n),
			(*C.uint8_t)(unsafe.Pointer(&text[0])), C.size_t(len(text)))
		if res.result != C.GHOSTTY_OUT_OF_SPACE {
			break
		}
		vt.text = make([]byte, max(2*cap(vt.text), int(res.needed)))
	}
	if res.result != C.GHOSTTY_SUCCESS {
		return 0, &ghostty.Error{Result: ghostty.Result(res.result)}
	}
	for x, cc := range vt.cells[:res.n] {
		c := screen.Cell{Width: 1, FG: s.DefaultFG, BG: s.DefaultBG}
		switch ghostty.CellWide(cc.width) {
		case ghostty.CellWideWide:
			c.Width = 2
		case ghostty.CellWideSpacerTail:
			c.Width = 0
		}
		if cc.text_len > 0 {
			t := vt.text[cc.text_off : uint32(cc.text_off)+uint32(cc.text_len)]
			// Keep the string the cell already has when the text is
			// the same: comparing does not allocate, converting does
			// (except for one byte).
			if old := row[x].Text; old == string(t) {
				c.Text = old
			} else {
				c.Text = string(t)
			}
		}
		if cc.flags&C.DTTY_CELL_FG != 0 {
			c.FG = cRGB(cc.fg)
		}
		if cc.flags&C.DTTY_CELL_BG != 0 {
			c.BG = cRGB(cc.bg)
		}
		c.SP = c.FG
		if cc.flags&C.DTTY_CELL_STYLED != 0 {
			st := &cc.style
			f := st.flags
			c.Bold = f&C.GHOSTTY_STYLE_FLAG_BOLD != 0
			c.Italic = f&C.GHOSTTY_STYLE_FLAG_ITALIC != 0
			c.Faint = f&C.GHOSTTY_STYLE_FLAG_FAINT != 0
			c.Invisible = f&C.GHOSTTY_STYLE_FLAG_INVISIBLE != 0
			c.Strike = f&C.GHOSTTY_STYLE_FLAG_STRIKETHROUGH != 0
			c.Overline = f&C.GHOSTTY_STYLE_FLAG_OVERLINE != 0
			c.Underline = underline(ghostty.SGRUnderline((f & C.GHOSTTY_STYLE_UNDERLINE_MASK) >> C.GHOSTTY_STYLE_UNDERLINE_SHIFT))
			c.SP = resolveC(st.underline_color, pal, c.FG)
			if f&C.GHOSTTY_STYLE_FLAG_INVERSE != 0 {
				c.FG, c.BG = c.BG, c.FG
			}
		}
		row[x] = c
	}
	return int(res.n), nil
}

func cRGB(c C.GhosttyColorRgb) screen.Color {
	return screen.Color(c.r)<<16 | screen.Color(c.g)<<8 | screen.Color(c.b)
}

// resolveC is resolve for a C GhosttyStyleColor.
func resolveC(sc C.GhosttyStyleColor, p *ghostty.Palette, def screen.Color) screen.Color {
	switch sc.tag {
	case C.GHOSTTY_STYLE_COLOR_RGB:
		return cRGB(*(*C.GhosttyColorRgb)(unsafe.Pointer(&sc.value)))
	case C.GHOSTTY_STYLE_COLOR_PALETTE:
		return rgb(p[*(*uint8)(unsafe.Pointer(&sc.value))])
	}
	return def
}

// Package font loads fonts with fontconfig and rasterizes glyphs with
// FreeType. FreeType reads TrueType, OpenType, Type 1 and bitmap fonts, so
// fonts that Pango no longer accepts (for example the Type 1 Courier 10
// Pitch) work here unchanged.
//
// Every glyph is fitted into the cells Neovim assigned to it: a glyph that
// is wider or taller than its cells is scaled down and centered instead of
// spilling into its neighbours. That keeps ambiguous-width characters and
// fallback fonts from leaving fragments on the screen.
//
// The exception is Nerd Font icons, drawn much wider than their single cell
// (their advance is one cell, their ink up to two). Glyph shrinks any such
// symbol into its cell and marks it Wide; Spill draws it over two cells. The
// caller uses Spill only for an icon in a private use area before a blank
// cell: an ordinary symbol, such as ☆ from a CJK font, stays in its cell so
// that its size does not depend on what follows it.
//
// Braille patterns are drawn without a font, on an even grid (braille), and
// so are box drawing characters, block elements and the Powerline separators
// (box).
package font

/*
#cgo pkg-config: freetype2 fontconfig
#include <stdlib.h>
#include <string.h>
#include <ft2build.h>
#include FT_FREETYPE_H
#include FT_SYNTHESIS_H
#include FT_TRUETYPE_TABLES_H
#include <fontconfig/fontconfig.h>

typedef struct {
	char *path;
	int index;
	int weight;
	int slant;
	int hintstyle;  // FC_HINT_NONE .. FC_HINT_FULL, -1 if unset
	int hinting;    // -1 if unset
	int antialias;  // -1 if unset
	int autohint;   // -1 if unset
	int family_ok;  // matched family equals the requested one
	int synth_bold;    // fontconfig asks for emboldening (FC_EMBOLDEN)
	int synth_oblique; // fontconfig asks for a slant (FC_MATRIX shear)
} ng_match_t;

static int ng_get_int(FcPattern *p, const char *obj, int def) {
	int v;
	return FcPatternGetInteger(p, obj, 0, &v) == FcResultMatch ? v : def;
}

static int ng_get_bool(FcPattern *p, const char *obj) {
	FcBool v;
	return FcPatternGetBool(p, obj, 0, &v) == FcResultMatch ? (int)v : -1;
}

static void ng_fill(FcPattern *font, const char *family, ng_match_t *out) {
	FcChar8 *file = NULL, *fam = NULL;
	FcPatternGetString(font, FC_FILE, 0, &file);
	out->path = file ? strdup((const char *)file) : NULL;
	out->index = ng_get_int(font, FC_INDEX, 0);
	out->weight = ng_get_int(font, FC_WEIGHT, FC_WEIGHT_REGULAR);
	out->slant = ng_get_int(font, FC_SLANT, FC_SLANT_ROMAN);
	out->hintstyle = ng_get_int(font, FC_HINT_STYLE, -1);
	out->hinting = ng_get_bool(font, FC_HINTING);
	out->antialias = ng_get_bool(font, FC_ANTIALIAS);
	out->autohint = ng_get_bool(font, FC_AUTOHINT);
	// A font without an italic or bold face: fontconfig's 90-synthetic.conf
	// marks the match oblique / bold and asks for a synthetic slant
	// (matrix) or emboldening instead of reporting the face as roman.
	out->synth_bold = ng_get_bool(font, FC_EMBOLDEN) == 1;
	FcMatrix *mat = NULL;
	out->synth_oblique = FcPatternGetMatrix(font, FC_MATRIX, 0, &mat) == FcResultMatch &&
		mat && mat->xy != 0;
	out->family_ok = 0;
	if (family) {
		for (int i = 0; FcPatternGetString(font, FC_FAMILY, i, &fam) == FcResultMatch; i++) {
			if (FcStrCmpIgnoreCase(fam, (const FcChar8 *)family) == 0) {
				out->family_ok = 1;
				break;
			}
		}
	}
}

// ng_match finds a font. family may be NULL. When ch is non-zero only a
// font that contains ch is accepted (used for fallback lookup), skipping
// the first skip such fonts. latin asks for a font for English instead of
// the locale's language: under a Japanese locale fontconfig otherwise
// prefers Japanese fonts, whose symbols are drawn two cells wide.
static int ng_match(const char *family, int bold, int italic, unsigned int ch,
                    int skip, int latin, ng_match_t *out) {
	FcPattern *pat = FcPatternCreate();
	if (family)
		FcPatternAddString(pat, FC_FAMILY, (const FcChar8 *)family);
	FcPatternAddInteger(pat, FC_WEIGHT, bold ? FC_WEIGHT_BOLD : FC_WEIGHT_REGULAR);
	FcPatternAddInteger(pat, FC_SLANT, italic ? FC_SLANT_ITALIC : FC_SLANT_ROMAN);
	FcPatternAddInteger(pat, FC_SPACING, FC_MONO);
	FcCharSet *cs = NULL;
	if (ch) {
		cs = FcCharSetCreate();
		FcCharSetAddChar(cs, ch);
		FcPatternAddCharSet(pat, FC_CHARSET, cs);
	}
	if (latin)
		FcPatternAddString(pat, FC_LANG, (const FcChar8 *)"en");
	FcConfigSubstitute(NULL, pat, FcMatchPattern);
	FcDefaultSubstitute(pat);

	int ok = 0;
	FcResult res;
	if (!ch) {
		FcPattern *m = FcFontMatch(NULL, pat, &res);
		if (m) {
			ng_fill(m, family, out);
			ok = out->path != NULL;
			FcPatternDestroy(m);
		}
	} else {
		FcFontSet *set = FcFontSort(NULL, pat, FcFalse, NULL, &res);
		for (int i = 0; set && i < set->nfont && !ok; i++) {
			FcCharSet *fcs;
			if (FcPatternGetCharSet(set->fonts[i], FC_CHARSET, 0, &fcs) != FcResultMatch)
				continue;
			if (!FcCharSetHasChar(fcs, ch))
				continue;
			if (skip > 0) {
				skip--;
				continue;
			}
			FcPattern *m = FcFontRenderPrepare(NULL, pat, set->fonts[i]);
			if (m) {
				ng_fill(m, family, out);
				ok = out->path != NULL;
				FcPatternDestroy(m);
			}
		}
		if (set)
			FcFontSetDestroy(set);
		FcCharSetDestroy(cs);
	}
	FcPatternDestroy(pat);
	return ok;
}

static int ng_ft_load(FT_Face face, unsigned int gi, int flags, int embolden, int oblique) {
	int err = FT_Load_Glyph(face, gi, flags);
	if (err)
		return err;
	if (face->glyph->format == FT_GLYPH_FORMAT_OUTLINE) {
		if (embolden)
			FT_GlyphSlot_Embolden(face->glyph);
		if (oblique)
			FT_GlyphSlot_Oblique(face->glyph);
	}
	return 0;
}

static int ng_ft_render(FT_Face face, int mono) {
	if (face->glyph->format == FT_GLYPH_FORMAT_BITMAP &&
	    face->glyph->bitmap.pixel_mode != FT_PIXEL_MODE_MONO)
		return 0;
	return FT_Render_Glyph(face->glyph, mono ? FT_RENDER_MODE_MONO : FT_RENDER_MODE_NORMAL);
}

enum {
	ng_load_default = FT_LOAD_DEFAULT,
	ng_load_no_hinting = FT_LOAD_NO_HINTING,
	ng_load_force_autohint = FT_LOAD_FORCE_AUTOHINT,
	ng_load_target_mono = FT_LOAD_TARGET_MONO,
	ng_load_target_light = FT_LOAD_TARGET_LIGHT,
	ng_load_target_normal = FT_LOAD_TARGET_NORMAL,
	ng_load_color = FT_LOAD_COLOR,
};

static FT_GlyphSlot ng_slot(FT_Face f) { return f->glyph; }
static long ng_ascender(FT_Face f) { return f->size->metrics.ascender; }
static long ng_descender(FT_Face f) { return f->size->metrics.descender; }

// ng_box gives the vertical box a fallback glyph is fitted into, in 26.6
// pixels: the typographic ascender and descender (OS/2) when they are
// tighter than the line metrics. CJK fonts put their em box there, while
// their line metrics add a line gap (Noto Sans CJK: 1.45 em).
static void ng_box(FT_Face f, long *asc, long *desc) {
	*asc = f->size->metrics.ascender;
	*desc = f->size->metrics.descender;
	if (!FT_IS_SCALABLE(f))
		return;
	TT_OS2 *os2 = FT_Get_Sfnt_Table(f, FT_SFNT_OS2);
	if (!os2 || os2->version == 0xFFFF || os2->sTypoAscender <= 0 || os2->sTypoDescender > 0)
		return;
	long a = FT_MulFix(os2->sTypoAscender, f->size->metrics.y_scale);
	long d = FT_MulFix(os2->sTypoDescender, f->size->metrics.y_scale);
	if (a - d < *asc - *desc) {
		*asc = a;
		*desc = d;
	}
}
static int ng_scalable(FT_Face f) { return FT_IS_SCALABLE(f) ? 1 : 0; }
static int ng_num_fixed(FT_Face f) { return f->num_fixed_sizes; }
static int ng_has_color(FT_Face f) { return FT_HAS_COLOR(f) ? 1 : 0; }
static int ng_ppem(FT_Face f) { return f->size->metrics.y_ppem; }
static int ng_fixed_height(FT_Face f, int i) { return f->available_sizes[i].height; }
*/
import "C"

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
	"unsafe"

	"github.com/Shougo/dtty/internal/width"
)

// Style selects a font variant.
type Style uint8

const (
	Bold Style = 1 << iota
	Italic
)

// Glyph is an 8-bit coverage bitmap positioned relative to the top-left
// corner of its cells.
type Glyph struct {
	X, Y   int // offset of the bitmap from the cell origin
	W, H   int
	Stride int
	Pix    []byte // W*H alpha values when Stride == W
	// RGBA is the glyph's own color for a color font (emoji): W*H*4
	// bytes, straight alpha, drawn as is instead of in the text color.
	// nil for other glyphs.
	RGBA []byte
	// Wide marks a one-cell symbol drawn much wider than its cell (a Nerd
	// Font icon, or ☆ from a CJK font), shrunk to fit; Spill has it at its
	// own size over two cells.
	Wide bool
}

// Empty reports whether the glyph has no pixels (for example a space).
func (g *Glyph) Empty() bool { return g.W == 0 || g.H == 0 }

type face struct {
	ft        C.FT_Face
	path      string
	index     int
	base      float64 // configured size in points
	sizeSet   float64 // last size passed to FT_Set_Char_Size
	loadFlags C.int
	mono      bool
	embolden  bool
	oblique   bool
	// color: the font has color glyphs (Noto Color Emoji, COLR fonts).
	color bool
	// px scales the metrics and bitmaps of a color bitmap font, whose
	// fixed strikes FreeType cannot scale (Noto Color Emoji has only
	// 109 pixels): 1 for every other font.
	px float64
	// drawn caches drawable for a color font.
	drawn map[rune]bool
}

type faceKey struct {
	path  string
	index int
	style Style
	size  float64
}

type glyphKey struct {
	text  string
	style Style
	cells int
	spill bool
}

// Set is a configured group of fonts: the 'guifont' list, the optional
// 'guifontwide' list and automatic fallbacks. It is not safe for concurrent
// use.
type Set struct {
	lib     C.FT_Library
	size    float64 // points
	dpi     float64
	spec    Spec
	wide    Spec
	faces   map[faceKey]*face
	byStyle map[Style][]*face // guifont faces, in order
	wideBy  map[Style][]*face // guifontwide faces
	fall    map[fallKey]*face
	emoji   map[rune]*face // emojiFace
	glyphs  map[glyphKey]*Glyph
	// ascii are the glyphs of one-byte texts in one cell, by style:
	// nearly every cell of a screen. Looking them up in glyphs, which
	// hashes the text, took most of the time of painting a row.
	ascii [(Bold | Italic) + 1][utf8.RuneSelf]*Glyph

	// Cell geometry in pixels.
	CellW, CellH int
	Baseline     int // distance from the top of a cell to the baseline
	Warnings     []string
}

type fallKey struct {
	r     rune
	style Style
	cells int
}

// fcInit initializes fontconfig once. Loading its caches takes a while,
// so ng starts it early on another goroutine (Warmup).
var fcInit = sync.OnceValue(func() error {
	if C.FcInit() == 0 {
		return errors.New("font: FcInit failed")
	}
	return nil
})

// Warmup initializes fontconfig ahead of the first NewSet. It is safe to
// call from any goroutine.
func Warmup() { fcInit() }

// NewSet loads the fonts named by guifont and guifontwide at the given DPI.
// linespace adds pixels to every row, like the 'linespace' option.
func NewSet(guifont, guifontwide string, dpi float64, linespace int) (*Set, error) {
	if err := fcInit(); err != nil {
		return nil, err
	}
	s := &Set{
		dpi:     dpi,
		spec:    ParseSpec(guifont),
		wide:    ParseSpec(guifontwide),
		faces:   map[faceKey]*face{},
		byStyle: map[Style][]*face{},
		wideBy:  map[Style][]*face{},
		fall:    map[fallKey]*face{},
		emoji:   map[rune]*face{},
		glyphs:  map[glyphKey]*Glyph{},
	}
	if C.FT_Init_FreeType(&s.lib) != 0 {
		return nil, errors.New("font: FT_Init_FreeType failed")
	}
	s.size = s.spec.Size
	if s.size == 0 {
		s.size = s.wide.Size
	}
	if s.size == 0 {
		s.size = DefaultSize
	}
	if len(s.spec.Families) == 0 {
		s.spec.Families = []string{"monospace"}
	}
	regular := s.facesFor(s.spec.Families, 0, s.size)
	if len(regular) == 0 {
		s.Close()
		return nil, fmt.Errorf("font: no usable font for %q", guifont)
	}
	if err := s.measure(regular[0], linespace); err != nil {
		s.Close()
		return nil, err
	}
	// Load the regular 'guifontwide' faces now, not on the first
	// double-width cell: Warnings is read only after NewSet returns, and a
	// missing family would otherwise fall back without a word.
	s.wides(0)
	return s, nil
}

// Close frees all FreeType resources.
func (s *Set) Close() {
	for _, f := range s.faces {
		C.FT_Done_Face(f.ft)
	}
	s.faces = nil
	if s.lib != nil {
		C.FT_Done_FreeType(s.lib)
		s.lib = nil
	}
}

// Describe tells which font files the regular style uses, for --trace:
// the 'guifont' faces, then the 'guifontwide' faces after "wide".
func (s *Set) Describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%.1fpt cell %dx%d", s.size, s.CellW, s.CellH)
	for _, f := range s.primaries(0) {
		fmt.Fprintf(&b, " %s", filepath.Base(f.path))
	}
	if fs := s.wides(0); len(fs) > 0 {
		b.WriteString(" wide")
		for _, f := range fs {
			fmt.Fprintf(&b, " %s@%.1fpt", filepath.Base(f.path), f.base)
		}
	}
	return b.String()
}

// Size returns the font size in points.
func (s *Set) Size() float64 { return s.size }

// facesFor loads the faces of a 'guifont' or 'guifontwide' list. As in
// GVim, a family that is not installed is skipped silently while another
// one in the list is found, so that one setting serves several machines;
// when none is, the regular style reports them all.
func (s *Set) facesFor(families []string, style Style, size float64) []*face {
	var out []*face
	var errs []string
	for _, fam := range families {
		f, err := s.load(fam, style, size)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		out = append(out, f)
	}
	if len(out) == 0 && style == 0 {
		s.Warnings = append(s.Warnings, errs...)
	}
	return out
}

func (s *Set) primaries(style Style) []*face {
	if fs, ok := s.byStyle[style]; ok {
		return fs
	}
	fs := s.facesFor(s.spec.Families, style, s.size)
	s.byStyle[style] = fs
	return fs
}

func (s *Set) wides(style Style) []*face {
	if fs, ok := s.wideBy[style]; ok {
		return fs
	}
	// 'guifontwide' may have its own size, as in GVim.
	size := s.wide.Size
	if size == 0 {
		size = s.size
	}
	fs := s.facesFor(s.wide.Families, style, size)
	s.wideBy[style] = fs
	return fs
}

// load opens the font fontconfig picks for family.
func (s *Set) load(family string, style Style, size float64) (*face, error) {
	return s.match(family, style, 0, size, 0, false)
}

// fallback opens the nth font (from 0) that fontconfig finds for
// character ch, drawn in cells cells. A one-cell character is looked up
// as for English text (see ng_match): with ambiwidth=single, an ambiguous
// symbol such as ↑ or ▲ is then drawn in a narrow glyph, not shrunk from
// a Japanese font's wide one.
func (s *Set) fallback(style Style, ch rune, cells int, size float64, nth int) (*face, error) {
	return s.match("", style, ch, size, nth, cells == 1)
}

func (s *Set) match(family string, style Style, ch rune, size float64, nth int, latin bool) (*face, error) {
	var cfam *C.char
	if family != "" {
		cfam = C.CString(family)
		defer C.free(unsafe.Pointer(cfam))
	}
	var m C.ng_match_t
	if C.ng_match(cfam, cbool(style&Bold != 0), cbool(style&Italic != 0), C.uint(ch), C.int(nth), cbool(latin), &m) == 0 {
		return nil, fmt.Errorf("font: no match for %q", family)
	}
	path := C.GoString(m.path)
	C.free(unsafe.Pointer(m.path))
	// A primary font that fontconfig silently replaced is not what the user
	// asked for; skip it so the next family in the list is used.
	if family != "" && ch == 0 && m.family_ok == 0 && family != "monospace" {
		return nil, fmt.Errorf("font: %q not found", family)
	}

	key := faceKey{path, int(m.index), style, size}
	if f, ok := s.faces[key]; ok {
		return f, nil
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var ft C.FT_Face
	if C.FT_New_Face(s.lib, cpath, C.FT_Long(m.index), &ft) != 0 {
		return nil, fmt.Errorf("font: cannot open %s", path)
	}
	f := &face{ft: ft, path: path, index: int(m.index), base: size, px: 1}
	f.embolden, f.oblique = synthesize(style, m)
	f.loadFlags, f.mono = loadFlags(m)
	if C.ng_has_color(ft) != 0 {
		f.color = true
		f.loadFlags |= C.ng_load_color
	}
	if err := s.setSize(f, size); err != nil {
		C.FT_Done_Face(ft)
		return nil, err
	}
	s.faces[key] = f
	return f, nil
}

// synthesize reports whether the style must be drawn by emboldening or
// slanting the face's glyphs: the font has no such face. fontconfig says
// so in two ways: the match is still roman / regular, or (with its
// 90-synthetic.conf, the common setup) the match is reported oblique /
// bold with a request to synthesize it.
func synthesize(style Style, m C.ng_match_t) (embolden, oblique bool) {
	embolden = style&Bold != 0 && (m.weight < C.FC_WEIGHT_DEMIBOLD || m.synth_bold != 0)
	oblique = style&Italic != 0 && (m.slant == C.FC_SLANT_ROMAN || m.synth_oblique != 0)
	return
}

// loadFlags honours the user's fontconfig rendering settings.
func loadFlags(m C.ng_match_t) (C.int, bool) {
	flags := C.int(C.ng_load_default)
	mono := m.antialias == 0
	switch {
	case m.hinting == 0 || m.hintstyle == C.FC_HINT_NONE:
		flags |= C.ng_load_no_hinting
	case mono:
		flags |= C.ng_load_target_mono
	case m.hintstyle == C.FC_HINT_SLIGHT || m.hintstyle == -1:
		flags |= C.ng_load_target_light
	default:
		flags |= C.ng_load_target_normal
	}
	if m.autohint == 1 {
		flags |= C.ng_load_force_autohint
	}
	return flags, mono
}

func (s *Set) setSize(f *face, pt float64) error {
	if f.sizeSet == pt {
		return nil
	}
	if C.ng_scalable(f.ft) != 0 {
		if C.FT_Set_Char_Size(f.ft, 0, C.FT_F26Dot6(math.Round(pt*64)),
			C.FT_UInt(s.dpi), C.FT_UInt(s.dpi)) != 0 {
			return fmt.Errorf("font: cannot set size of %s", f.path)
		}
	} else {
		// Bitmap font: pick the strike closest to the wanted pixel height.
		want := pt * s.dpi / 72
		best, bestDiff := 0, math.MaxFloat64
		for i := 0; i < int(C.ng_num_fixed(f.ft)); i++ {
			d := math.Abs(float64(C.ng_fixed_height(f.ft, C.int(i))) - want)
			if d < bestDiff {
				best, bestDiff = i, d
			}
		}
		if C.FT_Select_Size(f.ft, C.FT_Int(best)) != 0 {
			return fmt.Errorf("font: cannot select size of %s", f.path)
		}
		if ppem := float64(C.ng_ppem(f.ft)); f.color && ppem > 0 {
			f.px = want / ppem
		}
	}
	f.sizeSet = pt
	return nil
}

func ceil26(v C.long) int  { return int((v + 63) >> 6) }
func floor26(v C.long) int { return int(v >> 6) }

func (s *Set) measure(f *face, linespace int) error {
	gi := C.FT_Get_Char_Index(f.ft, 'M')
	if gi == 0 {
		gi = C.FT_Get_Char_Index(f.ft, '0')
	}
	if C.ng_ft_load(f.ft, gi, f.loadFlags, 0, 0) != 0 {
		return fmt.Errorf("font: cannot measure %s", f.path)
	}
	adv := C.ng_slot(f.ft).advance.x
	s.CellW = max(1, int(math.Round(float64(adv)/64)))
	asc := ceil26(C.ng_ascender(f.ft))
	desc := -floor26(C.ng_descender(f.ft))
	s.CellH = max(1, asc+desc+linespace)
	s.Baseline = asc + linespace/2
	return nil
}

// drawable reports whether f has r and can draw it. A color font may map
// r to a glyph that FreeType renders as nothing: a COLRv1 glyph (which
// FreeType cannot paint) over an empty outline. Such a font is passed
// over for r, so that another font draws it.
func (s *Set) drawable(f *face, r rune) bool {
	gi := C.FT_Get_Char_Index(f.ft, C.FT_ULong(r))
	if gi == 0 {
		return false
	}
	if !f.color {
		return true
	}
	if ok, seen := f.drawn[r]; seen {
		return ok
	}
	ok := false
	if s.setSize(f, f.base) == nil &&
		C.ng_ft_load(f.ft, gi, f.loadFlags, 0, 0) == 0 && C.ng_ft_render(f.ft, 0) == 0 {
		bm := C.ng_slot(f.ft).bitmap
		ok = bm.rows > 0 && bm.width > 0
	}
	if f.drawn == nil {
		f.drawn = map[rune]bool{}
	}
	f.drawn[r] = ok
	return ok
}

// faceFor picks the font for r: a color emoji font for an emoji (see
// emojiFace), then 'guifontwide' for double-width cells, then 'guifont' in
// order, then a fontconfig fallback.
func (s *Set) faceFor(r rune, style Style, cells int, emoji bool) (f *face, primary bool) {
	if emoji {
		if e := s.emojiFace(r); e != nil {
			return e, false
		}
	}
	if cells == 2 {
		for _, w := range s.wides(style) {
			if s.drawable(w, r) {
				return w, false
			}
		}
	}
	for i, p := range s.primaries(style) {
		if s.drawable(p, r) {
			return p, i == 0
		}
	}
	k := fallKey{r, style, cells}
	if fb, ok := s.fall[k]; ok {
		return fb, false
	}
	// The best font fontconfig finds for r, or the next ones if it cannot
	// draw r (a COLRv1 emoji font). nil if none can.
	var fb *face
	for nth := range maxFallbacks {
		g, err := s.fallback(style, r, cells, s.size, nth)
		if err != nil {
			break
		}
		if s.drawable(g, r) {
			fb = g
			break
		}
	}
	s.fall[k] = fb
	return fb, false
}

// emojiFace returns a color font that draws r, found through fontconfig's
// "emoji" family, or nil. An emoji comes from it before guifont and
// guifontwide, as terminals draw emoji in color: monospaced fonts such as
// VL Gothic, DejaVu Sans and FreeMono have black and white 😀 or ✨, and
// fontconfig ranks them before Noto Color Emoji. Emoji are drawn in the
// regular style.
func (s *Set) emojiFace(r rune) *face {
	if f, ok := s.emoji[r]; ok {
		return f
	}
	var found *face
	for nth := range maxFallbacks {
		f, err := s.match("emoji", 0, r, s.size, nth, false)
		if err != nil {
			break
		}
		if f.color && s.drawable(f, r) {
			found = f
			break
		}
	}
	s.emoji[r] = found
	return found
}

// maxFallbacks is how many fonts faceFor tries for a character that the
// configured fonts lack.
const maxFallbacks = 4

// Glyph returns the bitmap for text drawn in cells cells. text is the
// content of one grid cell: a base character optionally followed by
// combining characters. The result is cached.
func (s *Set) Glyph(text string, style Style, cells int) *Glyph {
	if len(text) == 1 && cells == 1 && text[0] < utf8.RuneSelf {
		g := &s.ascii[style&(Bold|Italic)][text[0]]
		if *g == nil {
			*g = s.cached(glyphKey{text, style, cells, false})
		}
		return *g
	}
	return s.cached(glyphKey{text, style, cells, false})
}

// Spill returns a one-cell symbol that Glyph marked Wide at its own size,
// drawn from its cell over the next one. Use it only for an icon in a
// private use area when the next cell is blank; it does not check either.
// For text that is not Wide it returns Glyph(text, style, 1).
func (s *Set) Spill(text string, style Style) *Glyph {
	if g := s.Glyph(text, style, 1); !g.Wide {
		return g
	}
	return s.cached(glyphKey{text, style, 1, true})
}

func (s *Set) cached(k glyphKey) *Glyph {
	if g, ok := s.glyphs[k]; ok {
		return g
	}
	g := s.render(k.text, k.style, k.cells, k.spill)
	s.glyphs[k] = g
	return g
}

// wideInk is how much wider than its cell a one-cell glyph must be drawn
// to count as a wide symbol. Letters that overhang a little (italic f,
// W in some fonts) stay as they are.
const wideInk = 1.25

// extent is the horizontal box of a glyph at the current size, in pixels
// from its origin: the advance, widened to cover ink that sticks out. ink
// is the box of the ink alone (empty, inkL == inkR, for a blank glyph).
func extent(f *face) (left, right, inkL, inkR float64) {
	slot := C.ng_slot(f.ft)
	adv := float64(slot.advance.x) / 64
	inkL = float64(slot.metrics.horiBearingX) / 64
	inkR = inkL + float64(slot.metrics.width)/64
	return math.Min(0, inkL) * f.px, math.Max(adv, inkR) * f.px, inkL * f.px, inkR * f.px
}

// spacing reports whether r, after the first character of a cell, takes
// space of its own: Neovim may put a grapheme cluster such as "ｶﾞ" (a
// halfwidth dakuten is not a combining mark) in one cell. Zero-width
// characters are drawn over the character before them.
func spacing(r rune) bool { return width.Rune(r, false) > 0 }

// layoutBox returns the horizontal box of text at the current size, in
// pixels from the origin of its first character: the characters that take
// space are laid out one after another by their advances. ink is the box
// of the ink alone. ok is false when the first character cannot be
// loaded.
func (s *Set) layoutBox(f *face, text string) (box, ink hbox, ok bool) {
	pen := 0.0
	for i, r := range text {
		if i > 0 && !spacing(r) {
			continue
		}
		gi := C.FT_Get_Char_Index(f.ft, C.FT_ULong(r))
		if gi == 0 && i > 0 {
			continue
		}
		if C.ng_ft_load(f.ft, gi, f.loadFlags, 0, 0) != 0 {
			if i == 0 {
				return hbox{}, hbox{}, false
			}
			continue
		}
		lo, hi, inkL, inkR := extent(f)
		b, k := hbox{pen + lo, pen + hi}, hbox{pen + inkL, pen + inkR}
		if i == 0 {
			box, ink = b, k
		} else {
			box, ink = box.union(b), ink.union(k)
		}
		pen += float64(C.ng_slot(f.ft).advance.x) / 64 * f.px
	}
	return box, ink, true
}

// hbox is a horizontal extent in pixels.
type hbox struct{ l, r float64 }

func (b hbox) w() float64 { return b.r - b.l }

// union is the box covering b and o. An empty box (no ink) adds nothing.
func (b hbox) union(o hbox) hbox {
	switch {
	case o.w() <= 0:
		return b
	case b.w() <= 0:
		return o
	}
	return hbox{math.Min(b.l, o.l), math.Max(b.r, o.r)}
}

func (s *Set) render(text string, style Style, cells int, spill bool) *Glyph {
	empty := &Glyph{}
	text = composeKana(text)
	base, _ := utf8.DecodeRuneInString(text)
	if base == utf8.RuneError || base == ' ' || text == "" {
		return empty
	}
	if cells == 1 && isBraille(text) {
		return s.braille(base)
	}
	if utf8.RuneLen(base) == len(text) { // not with a combining character
		if g := s.box(base, cells*s.CellW); g != nil {
			return g
		}
	}
	f, primary := s.faceFor(base, style, cells, isEmoji(text))
	if f == nil {
		return empty
	}
	availW := cells * s.CellW
	if spill {
		availW = 2 * s.CellW
	}
	if err := s.setSize(f, f.base); err != nil {
		return empty
	}
	boxL, boxR, scale, wide := s.fit(f, text, primary, cells, availW)
	if err := s.setSize(f, f.base*scale); err != nil {
		return empty
	}
	defer s.setSize(f, f.base)

	originX := 0
	switch {
	case spill:
		// From the cell's left edge, as a terminal draws it.
		originX = max(0, int(math.Round(-boxL*scale)))
	case !primary || cells != 1 || wide:
		// Center the glyph's box inside the cells. The origin may be left
		// of the cells when the box is the ink of a glyph whose advance is
		// wider than its ink (see fit); the ink is still inside.
		w := (boxR - boxL) * scale
		originX = int(math.Round((float64(availW)-w)/2 - boxL*scale))
	}
	canvas := newCanvas(availW, s.CellH)
	s.drawText(canvas, f, text, originX, s.baselineFor(f, primary))
	g := canvas.trim()
	g.Wide = wide && !spill
	return g
}

// fit measures text in face f at its configured size and returns its
// horizontal box, the scale that makes it fit availW pixels and the cell
// height, and whether a one-cell glyph is a wide symbol. Glyphs from the
// primary font in a single cell are trusted (scale 1) so that their
// hinting is not disturbed, unless they are wide symbols.
//
// A one-cell glyph is measured by its ink, not its advance: a CJK font
// gives symbols such as ↑ or │ (East Asian Ambiguous) a full-width
// advance although their ink is narrow, and the advance would shrink them
// to about half their size. Its ink is centered in the cell. Glyphs over
// more cells keep the advance, so that CJK characters line up.
func (s *Set) fit(f *face, text string, primary bool, cells, availW int) (boxL, boxR, scale float64, wide bool) {
	boxL, boxR, scale = 0, float64(s.CellW), 1
	box, ink, ok := s.layoutBox(f, text)
	if !ok {
		return boxL, boxR, scale, false
	}
	if cells == 1 && ink.w() > 0 {
		box = ink
	}
	boxL, boxR = box.l, box.r
	wide = cells == 1 && box.w() > wideInk*float64(s.CellW)
	if primary && cells == 1 && !wide {
		return boxL, boxR, scale, wide
	}
	if w := box.w(); w > float64(availW) {
		scale = math.Min(scale, float64(availW)/w)
	}
	var asc, desc C.long
	C.ng_box(f.ft, &asc, &desc)
	if h := float64(asc-desc) / 64 * f.px; h > float64(s.CellH) {
		scale = math.Min(scale, float64(s.CellH)/h)
	}
	return boxL, boxR, scale, wide
}

// baselineFor is where the baseline of face f, at its current size, goes
// in the cell: the primary font's own; for other fonts the same when
// their box fits, else the box centered in the cell.
func (s *Set) baselineFor(f *face, primary bool) int {
	if primary {
		return s.Baseline
	}
	var a, d C.long
	C.ng_box(f.ft, &a, &d)
	asc, desc := int(math.Ceil(float64(a)/64*f.px)), -int(math.Floor(float64(d)/64*f.px))
	if asc+desc <= s.CellH {
		return max(asc, min(s.Baseline, s.CellH-desc))
	}
	return (s.CellH-(asc+desc))/2 + asc
}

// drawText draws the characters of one cell into canvas, the first at
// originX. Characters that take space of their own follow the advance of
// the one before them; zero-width marks are drawn over it.
func (s *Set) drawText(canvas *canvas, f *face, text string, originX, baseline int) {
	emb, obl, mono := cbool(f.embolden), cbool(f.oblique), cbool(f.mono)
	pen, advance := 0, 0
	for i, r := range text {
		gi := C.FT_Get_Char_Index(f.ft, C.FT_ULong(r))
		if gi == 0 && i > 0 {
			continue // combining mark the font lacks; draw the base only
		}
		if i > 0 && spacing(r) {
			pen += advance
		}
		if C.ng_ft_load(f.ft, gi, f.loadFlags, emb, obl) != 0 || C.ng_ft_render(f.ft, mono) != 0 {
			continue
		}
		slot := C.ng_slot(f.ft)
		if spacing(r) || i == 0 {
			advance = int(math.Round(float64(slot.advance.x) / 64 * f.px))
		}
		left := int(math.Round(float64(slot.bitmap_left) * f.px))
		top := int(math.Round(float64(slot.bitmap_top) * f.px))
		x := originX + pen + left
		if i > 0 && !spacing(r) && int(slot.bitmap_left)+int(slot.bitmap.width) <= 0 {
			// A mark drawn wholly left of its origin is meant to follow the
			// advance of the character before it (Noto Sans CJK's U+309A
			// after a kana with no precomposed form). Marks in monospaced
			// fonts sit over their own origin and stay there.
			x += advance
		}
		canvas.draw(&slot.bitmap, x, baseline-top, f.px)
	}
}

// cbool converts b for C.
func cbool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// canvas accumulates coverage for one cell group, clipped to its bounds.
type canvas struct {
	w, h int
	pix  []byte
	// rgba holds straight-alpha color, w*h*4, once a color bitmap is drawn.
	rgba []byte
}

func newCanvas(w, h int) *canvas { return &canvas{w: w, h: h, pix: make([]byte, w*h)} }

// draw copies bitmap bm to the canvas with its top left at x0, y0,
// resized by scale (only color bitmap fonts are drawn with scale != 1).
// Coverage keeps the larger value where glyphs overlap; color pixels
// keep the color of the more opaque one.
func (c *canvas) draw(bm *C.FT_Bitmap, x0, y0 int, scale float64) {
	src, ok := newSource(bm)
	if !ok || scale <= 0 {
		return
	}
	if src.color {
		c.enableColor()
	}
	dw, dh := src.w, src.h
	if scale != 1 {
		dw = max(1, int(math.Round(float64(src.w)*scale)))
		dh = max(1, int(math.Round(float64(src.h)*scale)))
	}
	for dy := 0; dy < dh; dy++ {
		cy := y0 + dy
		if cy < 0 || cy >= c.h {
			continue
		}
		sy0, sy1 := span(dy, scale, src.h)
		for dx := 0; dx < dw; dx++ {
			cx := x0 + dx
			if cx < 0 || cx >= c.w {
				continue
			}
			sx0, sx1 := span(dx, scale, src.w)
			c.put(cy*c.w+cx, src.sum(sx0, sx1, sy0, sy1), src.color)
		}
	}
}

// span is the range [lo, hi) of source pixels that make up pixel d of a
// bitmap n pixels long resized by scale: a box filter.
func span(d int, scale float64, n int) (lo, hi int) {
	if scale == 1 {
		return d, d + 1
	}
	lo = int(float64(d) / scale)
	return lo, max(lo+1, min(n, int(float64(d+1)/scale)))
}

// enableColor makes the canvas keep color: gray pixels already drawn
// become white.
func (c *canvas) enableColor() {
	if c.rgba != nil {
		return
	}
	c.rgba = make([]byte, c.w*c.h*4)
	for i, a := range c.pix {
		if a != 0 {
			c.rgba[i*4], c.rgba[i*4+1], c.rgba[i*4+2], c.rgba[i*4+3] = 0xff, 0xff, 0xff, a
		}
	}
}

// put sets pixel i of the canvas from the source pixels summed in px.
func (c *canvas) put(i int, px pixelSum, color bool) {
	a := byte(px.a / px.n)
	if c.rgba != nil && a != 0 && a >= c.pix[i] {
		o := i * 4
		if color {
			// Back from premultiplied to straight alpha.
			c.rgba[o] = byte(min(255, px.r*255/px.a))
			c.rgba[o+1] = byte(min(255, px.g*255/px.a))
			c.rgba[o+2] = byte(min(255, px.b*255/px.a))
		} else {
			c.rgba[o], c.rgba[o+1], c.rgba[o+2] = 0xff, 0xff, 0xff
		}
		c.rgba[o+3] = a
	}
	if a > c.pix[i] {
		c.pix[i] = a
	}
}

// source reads the pixels of a FreeType bitmap.
type source struct {
	buf           []byte
	w, h          int
	pitch, apitch int
	mode          C.uchar
	color         bool // BGRA, premultiplied
}

// pixelSum is the sum of the premultiplied b, g, r and the coverage a of
// n source pixels.
type pixelSum struct{ b, g, r, a, n uint32 }

// newSource reports false for an empty bitmap or a pixel mode ng does
// not draw.
func newSource(bm *C.FT_Bitmap) (source, bool) {
	s := source{w: int(bm.width), h: int(bm.rows), pitch: int(bm.pitch), mode: bm.pixel_mode}
	if s.h == 0 || s.w == 0 || bm.buffer == nil {
		return s, false
	}
	switch s.mode {
	case C.FT_PIXEL_MODE_MONO, C.FT_PIXEL_MODE_GRAY, C.FT_PIXEL_MODE_BGRA:
	default:
		return s, false
	}
	s.apitch = s.pitch
	if s.apitch < 0 {
		s.apitch = -s.apitch
	}
	s.buf = unsafe.Slice((*byte)(unsafe.Pointer(bm.buffer)), s.apitch*s.h)
	s.color = s.mode == C.FT_PIXEL_MODE_BGRA
	return s, true
}

// sum adds up the source pixels in [x0, x1) x [y0, y1).
func (s source) sum(x0, x1, y0, y1 int) pixelSum {
	var p pixelSum
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			b, g, r, a := s.at(x, y)
			p = pixelSum{p.b + b, p.g + g, p.r + r, p.a + a, p.n + 1}
		}
	}
	return p
}

// at returns the premultiplied B, G, R and the coverage of pixel x, y.
func (s source) at(x, y int) (b, g, r, a uint32) {
	row := s.buf[y*s.apitch:]
	if s.pitch < 0 {
		row = s.buf[(s.h-1-y)*s.apitch:]
	}
	switch s.mode {
	case C.FT_PIXEL_MODE_MONO:
		if row[x>>3]&(0x80>>(x&7)) != 0 {
			return 0xff, 0xff, 0xff, 0xff
		}
		return 0, 0, 0, 0
	case C.FT_PIXEL_MODE_GRAY:
		v := uint32(row[x])
		return v, v, v, v
	default: // BGRA, premultiplied
		p := row[x*4:]
		return uint32(p[0]), uint32(p[1]), uint32(p[2]), uint32(p[3])
	}
}

// trim crops the canvas to the inked area.
func (c *canvas) trim() *Glyph {
	minX, minY, maxX, maxY := c.w, c.h, -1, -1
	for y := 0; y < c.h; y++ {
		for x := 0; x < c.w; x++ {
			if c.pix[y*c.w+x] != 0 {
				minX, maxX = min(minX, x), max(maxX, x)
				minY, maxY = min(minY, y), max(maxY, y)
			}
		}
	}
	if maxX < 0 {
		return &Glyph{}
	}
	w, h := maxX-minX+1, maxY-minY+1
	g := &Glyph{X: minX, Y: minY, W: w, H: h, Stride: w, Pix: make([]byte, w*h)}
	for y := range h {
		copy(g.Pix[y*w:(y+1)*w], c.pix[(minY+y)*c.w+minX:])
	}
	if c.rgba != nil {
		g.RGBA = make([]byte, w*h*4)
		for y := range h {
			copy(g.RGBA[y*w*4:(y+1)*w*4], c.rgba[((minY+y)*c.w+minX)*4:])
		}
	}
	return g
}

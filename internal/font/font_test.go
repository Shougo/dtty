package font

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseSpec(t *testing.T) {
	cases := []struct {
		in   string
		want Spec
	}{
		{"", Spec{}},
		{"Courier 10 Pitch OT:h11", Spec{Families: []string{"Courier 10 Pitch OT"}, Size: 11}},
		{"Courier 10 Pitch,Noto Sans Mono CJK JP:h12.5",
			Spec{Families: []string{"Courier 10 Pitch", "Noto Sans Mono CJK JP"}, Size: 12.5}},
		{"Fira_Code:h10:b", Spec{Families: []string{"Fira Code"}, Size: 10}},
		{`A\,B,C`, Spec{Families: []string{"A,B", "C"}}},
		{"*:h9", Spec{Size: 9}},
		// GVim GTK syntax: size as the last word.
		{"Courier 10 Pitch OT 16", Spec{Families: []string{"Courier 10 Pitch OT"}, Size: 16}},
		{"Noto Sans Mono CJK JP 14", Spec{Families: []string{"Noto Sans Mono CJK JP"}, Size: 14}},
		{"Courier 10 Pitch", Spec{Families: []string{"Courier 10 Pitch"}}},
		{"Courier 10 Pitch 12:h9", Spec{Families: []string{"Courier 10 Pitch 12"}, Size: 9}},
	}
	for _, c := range cases {
		if got := ParseSpec(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseSpec(%q) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

// newTestSet loads Courier 10 Pitch (a Type 1 font, the reason ng uses
// FreeType directly) if it is installed, else any monospace font.
func newTestSet(t *testing.T) *Set {
	t.Helper()
	s, err := NewSet("Courier 10 Pitch,monospace:h11", "", 96, 0)
	if err != nil {
		t.Skipf("no usable font: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func checkFits(t *testing.T, s *Set, g *Glyph, cells int, what string) {
	t.Helper()
	if g.X < 0 || g.Y < 0 || g.X+g.W > cells*s.CellW || g.Y+g.H > s.CellH {
		t.Errorf("%s: glyph %+v exceeds %d cell(s) of %dx%d",
			what, Glyph{X: g.X, Y: g.Y, W: g.W, H: g.H}, cells, s.CellW, s.CellH)
	}
	if len(g.Pix) != g.W*g.H {
		t.Errorf("%s: pixel buffer size %d, want %d", what, len(g.Pix), g.W*g.H)
	}
}

func TestMetricsAndASCII(t *testing.T) {
	s := newTestSet(t)
	if s.CellW <= 0 || s.CellH <= s.CellW || s.Baseline <= 0 || s.Baseline > s.CellH {
		t.Fatalf("bad metrics: cell %dx%d baseline %d", s.CellW, s.CellH, s.Baseline)
	}
	if g := s.Glyph(" ", 0, 1); !g.Empty() {
		t.Error("space should be empty")
	}
	for _, ch := range []string{"M", "g", "|", "_"} {
		g := s.Glyph(ch, 0, 1)
		if g.Empty() {
			t.Errorf("%q rendered empty", ch)
		}
		checkFits(t, s, g, 1, ch)
	}
	// 'g' has a descender: it must reach below the baseline.
	if g := s.Glyph("g", 0, 1); g.Y+g.H <= s.Baseline {
		t.Errorf("descender of g not below baseline: %+v baseline %d", g.Y+g.H, s.Baseline)
	}
}

func TestStylesAreCachedSeparately(t *testing.T) {
	s := newTestSet(t)
	r := s.Glyph("M", 0, 1)
	b := s.Glyph("M", Bold, 1)
	if r == b {
		t.Error("bold and regular share a cache entry")
	}
	if s.Glyph("M", 0, 1) != r {
		t.Error("glyph not cached")
	}
	checkFits(t, s, b, 1, "bold M")
	checkFits(t, s, s.Glyph("M", Bold|Italic, 1), 1, "bold italic M")
}

// CJK characters come from a fallback font and must fit their two cells;
// ambiguous-width characters such as ▽ must fit the single cell Neovim
// gives them with ambiwidth=single.
func TestFallbackFitsCells(t *testing.T) {
	s := newTestSet(t)
	g := s.Glyph("あ", 0, 2)
	if g.Empty() {
		t.Skip("no font with Japanese glyphs installed")
	}
	checkFits(t, s, g, 2, "あ")
	checkFits(t, s, s.Glyph("漢", 0, 2), 2, "漢")
	for _, ch := range []string{"▽", "▼", "○", "※"} {
		checkFits(t, s, s.Glyph(ch, 0, 1), 1, ch+" in 1 cell")
		checkFits(t, s, s.Glyph(ch, 0, 2), 2, ch+" in 2 cells")
	}
	// A two-cell glyph is roughly centered.
	left, right := g.X, 2*s.CellW-(g.X+g.W)
	if d := left - right; d > 3 || d < -3 {
		t.Errorf("あ not centered: left %d right %d", left, right)
	}
}

// A CJK font gives ↑ (East Asian Ambiguous) a full-width advance although
// its ink is narrow. In one cell it keeps its size, measured by its ink,
// instead of being shrunk to fit the advance into the cell.
func TestNarrowInkInOneCell(t *testing.T) {
	s, err := NewSet("Courier 10 Pitch,Noto Sans Mono CJK JP:h15", "", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	for _, ch := range []string{"↑", "↓", "│"} {
		f, _ := s.faceFor([]rune(ch)[0], 0, 1, false)
		if f == nil || !strings.Contains(f.path, "CJK") {
			t.Skip("Noto Sans Mono CJK JP not installed")
		}
		g := s.Glyph(ch, 0, 1)
		checkFits(t, s, g, 1, ch)
		if g.Wide {
			t.Errorf("%s marked Wide", ch)
		}
		if g.H < s.CellH*3/4 {
			t.Errorf("%s is %d pixels tall in a %d pixel cell: shrunk", ch, g.H, s.CellH)
		}
		left, right := g.X, s.CellW-(g.X+g.W)
		if d := left - right; d > 1 || d < -1 {
			t.Errorf("%s not centered: left %d right %d", ch, left, right)
		}
	}
}

func TestGuifontwide(t *testing.T) {
	s, err := NewSet("Courier 10 Pitch,monospace:h11", "IPAGothic,Noto Sans Mono CJK JP", 96, 2)
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	g := s.Glyph("漢", 0, 2)
	if g.Empty() {
		t.Skip("no CJK font")
	}
	checkFits(t, s, g, 2, "漢 with guifontwide")
}

func TestCombiningCharacter(t *testing.T) {
	s := newTestSet(t)
	g := s.Glyph("é", 0, 1)
	checkFits(t, s, g, 1, "e + combining acute")
	if g.Empty() {
		t.Error("empty")
	}
}

// As in GVim, a missing family in a list is skipped without a word when
// another one is found.
func TestUnknownFamilyFallsBack(t *testing.T) {
	s, err := NewSet("No Such Font Family,monospace:h10", "No Such Wide Font,monospace", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	if len(s.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", s.Warnings)
	}
	if s.Glyph("A", 0, 1).Empty() {
		t.Error("monospace fallback did not render")
	}
}

// A missing 'guifontwide' family must be reported when the set is made:
// the caller shows Warnings only then, and the wide faces were loaded
// lazily on the first double-width cell, so the warning was lost and the
// automatic fallback was used without a word.
func TestUnknownWideFamilyWarns(t *testing.T) {
	s, err := NewSet("Courier 10 Pitch,monospace:h11", "No Such Wide Font", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	if len(s.Warnings) == 0 {
		t.Error("expected a warning for the missing guifontwide family")
	}
	// Only where some installed font has the character.
	plain, err := NewSet("Courier 10 Pitch,monospace:h11", "", 96, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	if !plain.Glyph("漢", 0, 2).Empty() && s.Glyph("漢", 0, 2).Empty() {
		t.Error("automatic fallback did not render 漢")
	}
}

// Noto Sans CJK's line metrics are 1.45 em, taller than the cell of a
// Latin font at a similar size. Fitting them into the cell shrank every
// kanji to the same small size whatever the 'guifontwide' size, leaving a
// gap between characters. The em box (OS/2 typo metrics) is what must fit.
func TestWideFontFillsCells(t *testing.T) {
	s, err := NewSet("Courier 10 Pitch 15", "Noto Sans CJK JP:h18", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	if len(s.Warnings) != 0 {
		t.Skip(s.Warnings)
	}
	g := s.Glyph("漢", 0, 2)
	checkFits(t, s, g, 2, "漢 at h18")
	if want := 2 * s.CellW * 3 / 4; g.W < want {
		t.Errorf("漢 is %d pixels wide in two %d-pixel cells, want at least %d", g.W, s.CellW, want)
	}
	small, err := NewSet("Courier 10 Pitch 15", "Noto Sans CJK JP:h12", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer small.Close()
	if w := small.Glyph("漢", 0, 2).W; w >= g.W {
		t.Errorf("guifontwide size has no effect: 漢 is %d pixels at h12 and %d at h18", w, g.W)
	}
}

func TestDPIScalesCells(t *testing.T) {
	a := newTestSet(t)
	b, err := NewSet("Courier 10 Pitch,monospace:h11", "", 192, 0)
	if err != nil {
		t.Skip(err)
	}
	defer b.Close()
	if b.CellH < a.CellH*3/2 {
		t.Errorf("192 dpi cell height %d not ~2x of %d", b.CellH, a.CellH)
	}
}

// GVim and ng read the same settings: the GTK syntax gives the same cells
// as the :h syntax, and 'guifontwide' keeps its own size.
func TestGVimSyntaxAndWideSize(t *testing.T) {
	a, err := NewSet("Courier 10 Pitch:h16", "", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer a.Close()
	b, err := NewSet("Courier 10 Pitch 16", "", 96, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if a.CellW != b.CellW || a.CellH != b.CellH || b.Size() != 16 {
		t.Errorf(":h16 cell %dx%d, GTK syntax cell %dx%d size %v", a.CellW, a.CellH, b.CellW, b.CellH, b.Size())
	}

	big, err := NewSet("Courier 10 Pitch 16", "IPAGothic 16", 96, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer big.Close()
	small, err := NewSet("Courier 10 Pitch 16", "IPAGothic 10", 96, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer small.Close()
	gb, gs := big.Glyph("漢", 0, 2), small.Glyph("漢", 0, 2)
	if len(big.Warnings) != 0 || gb.Empty() || gs.Empty() {
		// Without IPAGothic both sets fall back to the same font at the
		// guifont size, and the sizes cannot differ.
		t.Skip("no IPAGothic")
	}
	if gs.H >= gb.H {
		t.Errorf("guifontwide size ignored: 10pt glyph %dpx tall, 16pt %dpx", gs.H, gb.H)
	}
	if big.CellW != small.CellW || big.CellH != small.CellH {
		t.Error("guifontwide size changed the cell size")
	}
}

// Japanese fonts rarely have italic or bold faces. fontconfig then
// reports the match as oblique with a request to slant it (its
// 90-synthetic.conf); ng must still slant the glyphs, both for
// 'guifontwide' and for a fallback font.
func TestSyntheticItalicCJK(t *testing.T) {
	for _, wide := range []string{"Noto Sans CJK JP", ""} {
		s, err := NewSet("Courier 10 Pitch,monospace:h14", wide, 96, 0)
		if err != nil {
			t.Skip(err)
		}
		r, i := s.Glyph("漢", 0, 2), s.Glyph("漢", Italic, 2)
		if r.Empty() {
			s.Close()
			t.Skip("no CJK font")
		}
		if d := skew(i) - skew(r); d < 1.5 {
			t.Errorf("guifontwide=%q: italic 漢 is not slanted (skew %.1f, regular %.1f)", wide, skew(i), skew(r))
		}
		s.Close()
	}
}

// skew is how far right the ink in the top third of g lies compared with
// the bottom third, in pixels.
func skew(g *Glyph) float64 {
	center := func(y0, y1 int) float64 {
		var sum, n float64
		for y := y0; y < y1; y++ {
			for x := 0; x < g.W; x++ {
				a := float64(g.Pix[y*g.Stride+x])
				sum += a * float64(x)
				n += a
			}
		}
		if n == 0 {
			return 0
		}
		return sum / n
	}
	return center(0, g.H/3) - center(g.H-g.H/3, g.H)
}

// Nerd Font icons advance one cell but are drawn up to two cells wide.
// Glyph shrinks them into their cell; Spill keeps their size over two.
func TestWideSymbol(t *testing.T) {
	s, err := NewSet("UDEV Gothic NF:h12", "", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	gear := ""
	g := s.Glyph(gear, 0, 1)
	if g.Empty() {
		t.Skip("font has no Nerd Font icons")
	}
	if !g.Wide {
		t.Fatal("U+F013 not marked Wide")
	}
	checkFits(t, s, g, 1, "U+F013 in its cell")
	sp := s.Spill(gear, 0)
	checkFits(t, s, sp, 2, "U+F013 spilled")
	if sp.W <= g.W || sp.X+sp.W <= s.CellW {
		t.Errorf("spilled U+F013 (x %d w %d) is not wider than its cell (%d)", sp.X, sp.W, s.CellW)
	}
	for _, ch := range []string{"a", "W", "f"} {
		for _, st := range []Style{0, Italic, Bold | Italic} {
			if s.Glyph(ch, st, 1).Wide {
				t.Errorf("%q (style %d) marked Wide", ch, st)
			}
			if s.Spill(ch, st) != s.Glyph(ch, st, 1) {
				t.Errorf("Spill(%q) differs from Glyph for an ordinary letter", ch)
			}
		}
	}
}

// A halfwidth dakuten (U+FF9E) is not a combining mark: Neovim 0.13 puts
// "ｶﾞ" in one two-cell grid cell, and the dakuten must be drawn after the
// kana, not on top of it.
func TestSpacingCluster(t *testing.T) {
	s := newTestSet(t)
	kana, mark := s.Glyph("ｶ", 0, 1), s.Glyph("ﾞ", 0, 1)
	if kana.Empty() || mark.Empty() {
		t.Skip("no font with halfwidth katakana")
	}
	g := s.Glyph("ｶﾞ", 0, 2)
	checkFits(t, s, g, 2, "ｶﾞ in two cells")
	if g.W < kana.W+mark.W {
		t.Errorf("ｶﾞ is %d pixels wide, want at least %d (ｶ %d + ﾞ %d side by side)",
			g.W, kana.W+mark.W, kana.W, mark.W)
	}
	// Neovim 0.12 puts the same cluster in one cell.
	checkFits(t, s, s.Glyph("ｶﾞ", 0, 1), 1, "ｶﾞ in one cell")
}

// A kana with a combining sound mark is drawn as the precomposed kana:
// fonts disagree on where U+3099 goes (VL Gothic: a full-width character
// with the dots at its left), and drawn over the kana it landed left of it.
func TestComposedKana(t *testing.T) {
	s := newTestSet(t)
	for _, c := range []struct{ decomposed, precomposed string }{
		{"か\u3099", "が"}, {"は\u309a", "ぱ"}, {"ウ\u3099", "ヴ"},
	} {
		want := s.Glyph(c.precomposed, 0, 2)
		if want.Empty() {
			t.Skip("no font with kana")
		}
		got := s.Glyph(c.decomposed, 0, 2)
		if got.X != want.X || got.Y != want.Y || got.W != want.W || got.H != want.H ||
			string(got.Pix) != string(want.Pix) {
			t.Errorf("%q is not drawn as %q", c.decomposed, c.precomposed)
		}
	}
}

// Noto Sans CJK draws U+309A as a zero-width mark wholly left of its
// origin: it follows the kana's advance. カ has no precomposed form with it.
func TestTrailingMark(t *testing.T) {
	s, err := NewSet("Courier 10 Pitch 15", "Noto Sans CJK JP", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	if len(s.Warnings) != 0 {
		t.Skip(s.Warnings)
	}
	kana, g := s.Glyph("カ", 0, 2), s.Glyph("カ\u309a", 0, 2)
	if g.X < kana.X {
		t.Errorf("the mark starts at x=%d, left of カ at x=%d", g.X, kana.X)
	}
	checkFits(t, s, g, 2, "カ\u309a")
}

// Noto Color Emoji has only 109-pixel bitmaps, which FreeType cannot
// scale: they were drawn at that size and clipped to the cells, and their
// colors were dropped. They must fit their two cells, in color.
func TestColorEmoji(t *testing.T) {
	s, err := NewSet("DejaVu Sans Mono:h24", "Noto Color Emoji", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	if len(s.Warnings) != 0 {
		t.Skip(s.Warnings)
	}
	for _, e := range []string{"🐍", "🚀", "🎉"} {
		g := s.Glyph(e, 0, 2)
		checkFits(t, s, g, 2, e)
		if g.W < s.CellW*3/2 || g.H < s.CellH/2 {
			t.Errorf("%s is %dx%d in two %dx%d cells: drawn too small or clipped", e, g.W, g.H, s.CellW, s.CellH)
		}
		if g.RGBA == nil {
			t.Errorf("%s has no colors", e)
			continue
		}
		gray := true
		for i := 0; i+3 < len(g.RGBA); i += 4 {
			if g.RGBA[i+3] != 0 && (g.RGBA[i] != g.RGBA[i+1] || g.RGBA[i+1] != g.RGBA[i+2]) {
				gray = false
				break
			}
		}
		if gray {
			t.Errorf("%s is drawn in gray only", e)
		}
	}
	if g := s.Glyph("a", 0, 1); g.RGBA != nil {
		t.Error("a glyph of a plain font has colors")
	}
}

// inChild reports whether the test runs in the child process that
// fontconfig configures with testdata added to the font directories and
// env set; in the parent it runs the child and returns false. fontconfig
// reads its configuration and the locale once per process.
func inChild(t *testing.T, name string, env ...string) bool {
	t.Helper()
	if os.Getenv("NG_FONT_CHILD") != "" {
		return true
	}
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(t.TempDir(), "fonts.conf")
	xml := `<?xml version="1.0"?><!DOCTYPE fontconfig SYSTEM "fonts.dtd"><fontconfig>` +
		`<include ignore_missing="yes">/etc/fonts/fonts.conf</include>` +
		`<dir>` + dir + `</dir><cachedir>` + t.TempDir() + `</cachedir></fontconfig>`
	if err := os.WriteFile(conf, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+name+"$", "-test.v")
	cmd.Env = append(os.Environ(), "NG_FONT_CHILD=1", "FONTCONFIG_FILE="+conf)
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s", out)
	}
	if strings.Contains(string(out), "--- SKIP") {
		t.Skipf("%s", out)
	}
	return false
}

// A glyph that renders to nothing in its font (a COLRv1 color glyph,
// which FreeType cannot draw, over an empty outline) must be taken from
// another font instead of leaving the cell blank. testdata/colrv1.ttf
// ("NG COLRv1 Test") is such a font for "A" and U+1F40D. fontconfig reads
// its configuration once, so the check runs in a child process that adds
// testdata to the font directories.
func TestUndrawableGlyphFallsBack(t *testing.T) {
	if !inChild(t, "TestUndrawableGlyphFallsBack") {
		return
	}
	s, err := NewSet("monospace:h12", "NG COLRv1 Test", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	if len(s.Warnings) != 0 {
		t.Skip(s.Warnings)
	}
	if s.Glyph("A", 0, 2).Empty() {
		t.Error(`"A" is blank: its COLRv1 glyph was used instead of another font's`)
	}
}

// With ambiwidth=single an ambiguous symbol missing from guifont is drawn
// in one cell. Under a Japanese locale fontconfig prefers Japanese fonts,
// whose wide ↑ and ▲ were shrunk to fit; the fallback for one cell looks
// for a narrow glyph instead. Two cells (ambiwidth=double) still take the
// locale's fonts. Courier 10 Pitch (Type 1) has none of the symbols.
func TestOneCellFallbackIgnoresLocale(t *testing.T) {
	if !inChild(t, "TestOneCellFallbackIgnoresLocale", "LANG=ja_JP.UTF-8", "LC_ALL=", "LC_CTYPE=", "FC_LANG=") {
		return
	}
	s, err := NewSet("Courier 10 Pitch:h15", "", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	if len(s.Warnings) != 0 {
		t.Skip(s.Warnings)
	}
	for _, r := range []string{"↑", "▲", "○"} {
		f, _ := s.faceFor([]rune(r)[0], 0, 1, false)
		if f == nil {
			t.Skipf("no font has %s", r)
		}
		if g := s.Glyph(r, 0, 1); g.Wide {
			t.Errorf("%s from %s is a wide glyph shrunk into one cell", r, f.path)
		}
	}
}

func TestIsEmoji(t *testing.T) {
	for text, want := range map[string]bool{
		"😀": true, "🎉": true, "✨": true, "⌚": true,
		"❤": false, "❤️": true, // VS16 asks for emoji
		"☺": false, "☺︎": false, "⌚︎": false, // VS15 asks for text
		"1️⃣": true, "🇯🇵": true,
		"a": false, "あ": false, "★": false, "▲": false,
	} {
		if got := isEmoji(text); got != want {
			t.Errorf("isEmoji(%q) = %v", text, got)
		}
	}
}

// An emoji is drawn in color even when guifontwide has a black and white
// glyph for it, as terminals draw it: DejaVu Sans has 😀.
func TestEmojiInColorBeforeGuifontwide(t *testing.T) {
	s, err := NewSet("DejaVu Sans Mono:h12", "DejaVu Sans:h12", 96, 0)
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	if len(s.Warnings) != 0 {
		t.Skip(s.Warnings)
	}
	if s.emojiFace('🎉') == nil {
		t.Skip("no color emoji font")
	}
	if g := s.Glyph("😀", 0, 2); g.RGBA == nil {
		t.Error("😀 is drawn in black and white from guifontwide")
	}
	if g := s.Glyph("☺︎", 0, 1); g.RGBA != nil {
		t.Error("☺︎ (VS15, text) is drawn in color")
	}
}

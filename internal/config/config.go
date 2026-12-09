// Package config reads dtty's configuration file,
// $XDG_CONFIG_HOME/dtty/config.toml (~/.config/dtty/config.toml when
// XDG_CONFIG_HOME is not set).
//
// A missing file is not an error: every setting has a built-in default.
// Unknown keys are errors, so that a misspelled key is reported instead
// of being silently ignored.
//
// Example:
//
//	term = "xterm-ghostty"
//	scrollback = 10000
//
//	[font]
//	family = ["JetBrains Mono", "Noto Sans Mono CJK JP"]
//	size = 11.5
//
//	[colors]
//	foreground = "#c0caf5"
//	background = "#1a1b26"
//	cursor = "#c0caf5"
//	palette = ["#15161e", "#f7768e", "#9ece6a", "#e0af68",
//	           "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6"]
//
// The package has no dependency on libghostty or SDL.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Color is a 24-bit RGB value, 0xRRGGBB.
type Color uint32

// RGB returns the components of c.
func (c Color) RGB() (r, g, b uint8) {
	return uint8(c >> 16), uint8(c >> 8), uint8(c)
}

// ParseColor parses "#rrggbb" or "#rgb" (the "#" may be left out).
func ParseColor(s string) (Color, error) {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 {
		return 0, fmt.Errorf("bad color %q: want #rrggbb or #rgb", s)
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 0, fmt.Errorf("bad color %q: want #rrggbb or #rgb", s)
	}
	return Color(v), nil
}

// OptColor is a color that may be unset.
type OptColor struct {
	Color Color
	Set   bool
}

// Font is the [font] table.
type Font struct {
	// Family lists the font families, first match first. Characters
	// missing from all of them come from fontconfig's fallback.
	Family []string
	// WideFamily lists families used for double-width characters
	// before Family (as 'guifontwide' in ng). Empty: use Family.
	WideFamily []string
	// Size is the size in points.
	Size float64
	// Linespace is extra pixels between rows.
	Linespace int
}

// Colors is the [colors] table. An unset color keeps libghostty's
// default.
type Colors struct {
	Foreground OptColor
	Background OptColor
	// Cursor is the cursor color; unset draws the cursor in the text
	// color of the cell under it.
	Cursor OptColor
	// Palette replaces palette entries from index 0: 16 entries give the
	// ANSI colors, up to 256 are accepted.
	Palette []Color
}

// Config is the whole configuration.
type Config struct {
	// Term is $TERM for the program.
	Term string
	// Scrollback is the maximum number of scrollback lines.
	Scrollback uint
	Font       Font
	Colors     Colors
}

// Default sizes and names, used when the file does not set them.
const (
	DefaultTerm       = "xterm-ghostty"
	DefaultScrollback = 10000
	DefaultFontSize   = 11.0
)

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Term:       DefaultTerm,
		Scrollback: DefaultScrollback,
		Font: Font{
			Family: []string{"monospace"},
			Size:   DefaultFontSize,
		},
	}
}

// Path returns the configuration file path:
// $XDG_CONFIG_HOME/dtty/config.toml, or ~/.config/dtty/config.toml.
func Path() (string, error) {
	if d := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "dtty", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "dtty", "config.toml"), nil
}

// Load reads the file at path. A missing file gives Default(); a file
// that cannot be parsed is an error that names the file.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), err
	}
	cfg, err := Parse(data)
	if err != nil {
		return Default(), fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// file mirrors the TOML layout. Font families accept a string or a list
// of strings, so they are decoded as any.
type file struct {
	Term       *string `toml:"term"`
	Scrollback *int64  `toml:"scrollback"`
	Font       struct {
		Family     any      `toml:"family"`
		WideFamily any      `toml:"wide_family"`
		Size       *float64 `toml:"size"`
		Linespace  *int     `toml:"linespace"`
	} `toml:"font"`
	Colors struct {
		Foreground *string  `toml:"foreground"`
		Background *string  `toml:"background"`
		Cursor     *string  `toml:"cursor"`
		Palette    []string `toml:"palette"`
	} `toml:"colors"`
}

// Parse parses the contents of a configuration file. Settings it does
// not contain keep their defaults.
func Parse(data []byte) (Config, error) {
	cfg := Default()
	var f file
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		var se *toml.StrictMissingError
		if errors.As(err, &se) {
			return cfg, errors.New(strings.TrimSpace(se.String()))
		}
		var de *toml.DecodeError
		if errors.As(err, &de) {
			row, col := de.Position()
			return cfg, fmt.Errorf("line %d, column %d: %s", row, col, de.Error())
		}
		return cfg, err
	}

	if f.Term != nil {
		if *f.Term == "" {
			return cfg, errors.New("term: must not be empty")
		}
		cfg.Term = *f.Term
	}
	if f.Scrollback != nil {
		if *f.Scrollback < 0 {
			return cfg, errors.New("scrollback: must not be negative")
		}
		cfg.Scrollback = uint(*f.Scrollback)
	}

	if f.Font.Family != nil {
		fam, err := families("font.family", f.Font.Family)
		if err != nil {
			return cfg, err
		}
		if len(fam) > 0 {
			cfg.Font.Family = fam
		}
	}
	if f.Font.WideFamily != nil {
		fam, err := families("font.wide_family", f.Font.WideFamily)
		if err != nil {
			return cfg, err
		}
		cfg.Font.WideFamily = fam
	}
	if f.Font.Size != nil {
		if *f.Font.Size <= 0 {
			return cfg, errors.New("font.size: must be positive")
		}
		cfg.Font.Size = *f.Font.Size
	}
	if f.Font.Linespace != nil {
		cfg.Font.Linespace = *f.Font.Linespace
	}

	for _, c := range []struct {
		name string
		in   *string
		out  *OptColor
	}{
		{"colors.foreground", f.Colors.Foreground, &cfg.Colors.Foreground},
		{"colors.background", f.Colors.Background, &cfg.Colors.Background},
		{"colors.cursor", f.Colors.Cursor, &cfg.Colors.Cursor},
	} {
		if c.in == nil {
			continue
		}
		v, err := ParseColor(*c.in)
		if err != nil {
			return cfg, fmt.Errorf("%s: %w", c.name, err)
		}
		*c.out = OptColor{Color: v, Set: true}
	}
	if len(f.Colors.Palette) > 256 {
		return cfg, fmt.Errorf("colors.palette: %d entries, at most 256", len(f.Colors.Palette))
	}
	for i, s := range f.Colors.Palette {
		v, err := ParseColor(s)
		if err != nil {
			return cfg, fmt.Errorf("colors.palette[%d]: %w", i, err)
		}
		cfg.Colors.Palette = append(cfg.Colors.Palette, v)
	}
	return cfg, nil
}

// families accepts "Name" or ["Name", ...].
func families(key string, v any) ([]string, error) {
	var out []string
	switch v := v.(type) {
	case string:
		out = []string{v}
	case []any:
		for i, e := range v {
			s, ok := e.(string)
			if !ok {
				return nil, fmt.Errorf("%s[%d]: want a string", key, i)
			}
			out = append(out, s)
		}
	default:
		return nil, fmt.Errorf("%s: want a string or a list of strings", key)
	}
	var kept []string
	for _, s := range out {
		if s = strings.TrimSpace(s); s != "" {
			kept = append(kept, s)
		}
	}
	return kept, nil
}

// GUIFont returns families and size in the 'guifont' form that package
// font parses: "Family One,Family Two:h11". Commas and colons in names
// are escaped. It returns "" for no families.
func GUIFont(families []string, size float64) string {
	if len(families) == 0 {
		return ""
	}
	esc := strings.NewReplacer(",", `\,`, ":", `\:`)
	parts := make([]string, len(families))
	for i, f := range families {
		parts[i] = esc.Replace(f)
	}
	return strings.Join(parts, ",") + ":h" + strconv.FormatFloat(size, 'f', -1, 64)
}

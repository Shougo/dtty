// Command dtty-kms is dtty on the Linux VT: it draws with KMS and reads
// the keyboard and mouse with libinput, without a display server. Run it
// after logging in on a VT (Ctrl+Alt+F3); logind or seatd lends it the
// display and input devices.
//
// Usage:
//
//	dtty-kms [-version] [-config file] [-font spec] [-term name] [-output connector] [-dpi n] [-session name] [-e command [args...]]
//	dtty-kms -sessions
//
// With -session, the program runs in a session daemon that dtty in a
// window can attach to as well (docs/vt-design.md, stage 2).
//
// It reads the same config.toml as dtty; the [kms] table holds what only
// the VT needs.
package main

import (
	"flag"
	"time"

	"github.com/Shougo/dtty/internal/cli"
	"github.com/Shougo/dtty/internal/config"
	"github.com/Shougo/dtty/internal/input"
	"github.com/Shougo/dtty/internal/kms"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/xkb"
)

func main() {
	f := cli.NewFlags("dtty-kms", "console", time.Now())
	output := flag.String("output", "", "connector to use, as HDMI-A-1 (overrides kms.output in the file)")
	dpi := flag.Float64("dpi", 0, "pixel density of every display (overrides kms.dpi and kms.display in the file)")
	f.Parse()

	opt := kmsOptions(f.Options())
	// The grid gets its size from the display; this is only the size
	// the program starts with.
	opt.Cols, opt.Rows = 80, 24
	if *output != "" {
		opt.Output = *output
	}
	if *dpi > 0 {
		// The flag is for every display, over the config file.
		opt.DPI, opt.DisplayDPI = *dpi, nil
	}
	f.Session(&opt.Options)

	if err := kms.Run(opt); err != nil {
		f.Fail(1, err)
	}
}

// kmsOptions adds to base what only the VT needs: the [kms] table.
func kmsOptions(cfg config.Config, base ui.Options) kms.Options {
	opt := kms.Options{
		Options:  base,
		Output:   cfg.KMS.Output,
		Displays: cfg.KMS.Displays,
		DPI:      cfg.KMS.DPI,
		Keymap: xkb.Names{
			Rules: cfg.KMS.XKBRules, Model: cfg.KMS.XKBModel,
			Layout: cfg.KMS.XKBLayout, Variant: cfg.KMS.XKBVariant,
			Options: cfg.KMS.XKBOptions,
		},
		RepeatDelay: time.Duration(cfg.KMS.RepeatDelay) * time.Millisecond,
		Touchpad: input.Touchpad{
			Accel: cfg.KMS.Touchpad.Accel, Tap: cfg.KMS.Touchpad.Tap,
			DWT: cfg.KMS.Touchpad.DWT, NaturalScroll: cfg.KMS.Touchpad.NaturalScroll,
		},
		Mouse: input.Mouse{
			Accel: cfg.KMS.Mouse.Accel, AccelProfile: cfg.KMS.Mouse.AccelProfile,
			NaturalScroll: cfg.KMS.Mouse.NaturalScroll, LeftHanded: cfg.KMS.Mouse.LeftHanded,
		},
	}
	for name, d := range cfg.KMS.Display {
		if d.DPI > 0 {
			if opt.DisplayDPI == nil {
				opt.DisplayDPI = map[string]float64{}
			}
			opt.DisplayDPI[name] = d.DPI
		}
	}
	if cfg.KMS.RepeatRate > 0 {
		opt.RepeatInterval = time.Second / time.Duration(cfg.KMS.RepeatRate)
	}
	// No desktop to open links with, unless a command was chosen.
	if !cfg.Link.CommandSet {
		opt.Link.Command = nil
	}
	return opt
}

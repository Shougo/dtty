# dtty

**A simple terminal emulator for Linux, written in Go on top of
[libghostty-vt](https://github.com/ghostty-org/ghostty).**

dtty targets both Wayland and X11. It is at an early stage: it runs your
shell, shows its output with colors, wide characters and emoji, takes
keyboard input (including an input method such as Fcitx 5 or IBus), and
keeps a scrollback. There are no tabs or splits, by design.

The window, input method and drawing code come from
[ng](https://github.com/Shougo/ng), a small Neovim GUI by the same author.

## Requirements

| Tool | Version | Used for |
| --- | --- | --- |
| [Go](https://go.dev/) | 1.26 or newer | building dtty (required by go-libghostty) |
| [Zig](https://ziglang.org/) | **0.17.x** (built with 0.17.1) | building libghostty-vt once |
| pkg-config | any | finding the C libraries from cgo |
| C compiler | any (gcc or clang) | cgo |
| [SDL](https://www.libsdl.org/) | 3.2 or newer | window, input, drawing |
| FreeType, fontconfig | any | fonts |

On Arch Linux: `pacman -S go zig sdl3 freetype2 fontconfig pkgconf gcc`
(check that `zig version` is 0.17.x).

The Go bindings are [go-libghostty](https://github.com/mitchellh/go-libghostty)
(`go.mitchellh.com/libghostty`).

## Building

### 1. Build libghostty-vt (once)

libghostty-vt has no prebuilt Linux packages, so build it from the Ghostty
source tree. It must be built with Zig 0.17; other minor versions fail.
This was confirmed with **Zig 0.17.1** and the tag **`vt-1.0.2`**.

```sh
git clone --depth 1 --branch vt-1.0.2 https://github.com/ghostty-org/ghostty
cd ghostty
zig build -Demit-lib-vt -Doptimize=ReleaseFast --prefix "$HOME/.local/libghostty-vt"
```

This installs:

```
$HOME/.local/libghostty-vt/
├── include/ghostty/vt.h, include/ghostty/vt/*.h
└── lib/
    ├── libghostty-vt.a, libghostty-vt.so*
    └── pkgconfig/libghostty-vt.pc, libghostty-vt-static.pc
```

### 2. Build dtty

```sh
export PKG_CONFIG_PATH="$HOME/.local/libghostty-vt/lib/pkgconfig"
go build ./cmd/dtty
./dtty
```


dtty links libghostty-vt statically by default, so the binary depends only
on libc and does not need `PKG_CONFIG_PATH` or `LD_LIBRARY_PATH` at run
time (SDL3, FreeType and fontconfig are still linked dynamically). To link
the shared library instead, build with `-tags dynamic` and set
`LD_LIBRARY_PATH="$HOME/.local/libghostty-vt/lib"` when running.

## Usage

```
dtty [-font spec] [-term name] [-geometry COLSxROWS] [-trace] [-e command [args...]]
```

| Option | Default | Meaning |
| --- | --- | --- |
| `-font` | `monospace:h11` | font list, `Family One,Family Two:h11` (as `'guifont'` in ng) |
| `-term` | `xterm-ghostty` | `$TERM` for the program |
| `-geometry` | `80x24` | initial size in cells |
| `-trace` | off | print startup timings to stderr |
| `-e` | `$SHELL` | run the remaining arguments instead of the shell |

`xterm-ghostty` needs Ghostty's terminfo entry. If it is not installed
(`infocmp xterm-ghostty` fails), use `-term xterm-256color`.

| Key | Action |
| --- | --- |
| Ctrl+Shift+V, Shift+Insert | paste the clipboard |
| Middle click | paste the primary selection |
| Shift+PageUp / Shift+PageDown, wheel | scroll back |

## Layout

| Package | Role | From ng |
| --- | --- | --- |
| `cmd/dtty` | command line | new |
| `internal/gui` | SDL3 window, event loop, keys, input method | ported (`internal/gui`) |
| `internal/vt` | libghostty-vt terminal; copies its state into `screen`; encodes keys, pastes, focus | new |
| `internal/screen` | cells with resolved colors, cursor, dirty rows | new (replaces ng's `screen`) |
| `internal/paint` | draws `screen` (rows, cursor, preedit) | ported (`internal/paint`) |
| `internal/pty` | starts the program on a pty (standard library only) | new |
| `internal/font`, `internal/width`, `internal/atlas` | FreeType/fontconfig glyphs, character widths, glyph atlas | copied (one test format string fixed for Go 1.26 vet) |

## License

MIT, as ng. See [LICENSE](LICENSE).

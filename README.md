# dtty

**A simple terminal emulator for Linux, written in Go on top of
[libghostty-vt](https://github.com/ghostty-org/ghostty).**

dtty targets both Wayland and X11. It is at an early stage: it runs your
shell, shows its output with colors, wide characters and emoji, takes
keyboard input (including an input method such as Fcitx 5 or IBus),
shows images sent with the Kitty graphics protocol, and keeps a
scrollback. There are no tabs or splits, by design.

The window, input method and drawing code come from
[ng](https://github.com/Shougo/ng), a small Neovim GUI by the same author.

A second, experimental binary, `dtty-kms`, runs dtty on the Linux VT
(the text console) without a display server: see
[On the Linux VT](#on-the-linux-vt-dtty-kms).

## Prebuilt binaries

Each [release](https://github.com/Shougo/dtty/releases) has archives for
Linux on x86-64 (`amd64`) and ARM64 (`arm64`), so you do not need Zig or
libghostty-vt. libghostty-vt and SDL3 are linked in; the binary needs
glibc 2.35 or newer (Ubuntu 22.04, Debian 12, or newer), FreeType and
fontconfig, which every desktop has, and OpenGL 3.3 (any GPU driver of
the last decade, or Mesa's llvmpipe without a GPU).

```sh
tar -xzf dtty-v*-linux-amd64.tar.gz
./dtty-v*-linux-amd64/dtty -version
```

The archive also holds `dtty-kms`, which needs no SDL or OpenGL but
libinput, libseat and xkbcommon (installed with most Wayland desktops).

The archives are built by `.github/workflows/release-build.yml` when a
tag `v*` is pushed. `SHA256SUMS` lists their checksums.

Releases after v0.8.2 are immutable and attested. With the
[GitHub CLI](https://cli.github.com/), check that an archive is the one
that was published, and that this repository's workflow built it:

```sh
gh release verify-asset <tag> dtty-<tag>-linux-amd64.tar.gz --repo Shougo/dtty
gh attestation verify dtty-<tag>-linux-amd64.tar.gz --repo Shougo/dtty \
  --signer-workflow Shougo/dtty/.github/workflows/release-build.yml \
  --source-ref refs/tags/<tag>
```

## Requirements

To build from source:

| Tool | Version | Used for |
| --- | --- | --- |
| [Go](https://go.dev/) | 1.26 or newer | building dtty (required by go-libghostty) |
| [Zig](https://ziglang.org/) | **0.17.x** (built with 0.17.1) | building libghostty-vt once |
| pkg-config | any | finding the C libraries from cgo |
| C compiler | any (gcc or clang) | cgo |
| [SDL](https://www.libsdl.org/) | 3.2 or newer | window, input, OpenGL context |
| FreeType, fontconfig | any | fonts |
| libinput, libseat, libudev, xkbcommon | libinput 1.19 or newer | `dtty-kms` only: input devices, the seat, the keyboard layout |

On Arch Linux: `pacman -S go zig sdl3 freetype2 fontconfig pkgconf gcc`
(check that `zig version` is 0.17.x), and for `dtty-kms`
`pacman -S libinput seatd libxkbcommon`.

The Go bindings are [go-libghostty](https://github.com/mitchellh/go-libghostty)
(`go.mitchellh.com/libghostty`).

## Building

### 1. Build libghostty-vt (once)

libghostty-vt has no prebuilt Linux packages, so build it from the Ghostty
source tree. It must be built with Zig 0.17; other minor versions fail.
This was confirmed with **Zig 0.17.1** and the tag **`vt-1.1.0`**.

```sh
git clone --depth 1 --branch vt-1.1.0 https://github.com/ghostty-org/ghostty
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
go build ./cmd/dtty-kms   # optional: the VT front end
```


dtty links libghostty-vt statically by default, so the binary depends only
on libc and does not need `PKG_CONFIG_PATH` or `LD_LIBRARY_PATH` at run
time (SDL3, FreeType and fontconfig are still linked dynamically). To link
the shared library instead, build with `-tags dynamic` and set
`LD_LIBRARY_PATH="$HOME/.local/libghostty-vt/lib"` when running.

### Continuous integration

`.github/workflows/ci.yml` runs `go vet`, `gofmt`, `go test -race` and
`go build` on Arch Linux for every push. libghostty-vt is built there by
`.github/actions/libghostty-vt` with the versions above and cached, so
only the first run after a version change pays for the Zig build. To move
to another libghostty-vt or Zig, change the defaults of that action
(`ghostty-ref`, `ghostty-commit`, `zig-version`) and the versions in
this README together. The release build does not use the cache, and
`release-build.yml` fixes its versions of Go and SDL.

## Usage

```
dtty [-version] [-config file] [-font spec] [-term name] [-geometry COLSxROWS] [-trace] [-session name] [-e command [args...]]
dtty -sessions
```

| Option | Default | Meaning |
| --- | --- | --- |
| `-config` | `$XDG_CONFIG_HOME/dtty/config.toml` | configuration file (see below) |
| `-font` | from the file | font list, `Family One,Family Two:h11` (as `'guifont'` in ng); overrides `[font]` |
| `-term` | from the file | `$TERM` for the program; overrides `term` |
| `-geometry` | `80x24` | initial size in cells |
| `-trace` | off | print startup timings to stderr |
| `-version` | | print the version (and the libghostty-vt linked in) and exit |
| `-e` | `command` in the file, else `$SHELL` | run the remaining arguments instead |
| `-session` | | run the program in session `name`, shared with other windows and VTs (see [Sessions](#sessions)) |
| `-sessions` | | list the running sessions and exit |

`xterm-ghostty` needs Ghostty's terminfo entry. If it is not installed
(`infocmp xterm-ghostty` fails), use `-term xterm-256color` or set
`term` in the configuration file.

## Configuration

dtty reads `$XDG_CONFIG_HOME/dtty/config.toml`
(`~/.config/dtty/config.toml` when `XDG_CONFIG_HOME` is not set). The
file is optional, and every key in it is optional: what it leaves out
keeps the default below. An unknown key or a bad value is reported on
stderr, and dtty then starts with the built-in settings. Changes take
effect the next time dtty starts.

```toml
command = "zsh"          # or ["zsh", "-l"]
term = "xterm-ghostty"
scrollback = 10000
copy_on_select = true    # false, or "clipboard" to copy to the clipboard too
mouse_hide_while_typing = true

[font]
family = ["JetBrains Mono", "Noto Sans Mono CJK JP"]  # or one string
# wide_family = "Noto Sans Mono CJK JP"  # tried first for wide characters
size = 11
linespace = 0

[colors]
foreground = "#c0caf5"
background = "#1a1b26"
cursor = "#c0caf5"
cursor_text = "#1a1b26"
# selection_foreground = "#c0caf5"   # unset: reverse the cell's colors
# selection_background = "#33467c"
# 0-7: black red green yellow blue magenta cyan white; 8-15: bright
palette = [
  "#15161e", "#f7768e", "#9ece6a", "#e0af68",
  "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6",
  "#414868", "#f7768e", "#9ece6a", "#e0af68",
  "#7aa2f7", "#bb9af7", "#7dcfff", "#c0caf5",
]

[cursor]
style = "block"          # bar, underline, block_hollow
blink = false

[link]
url = true               # URLs in the text
osc8 = true              # hyperlinks made with OSC 8
modifiers = ""           # e.g. "ctrl" to need Ctrl, as in Ghostty
command = "xdg-open"     # or ["firefox", "--new-tab"]
```

| Key | Default | Meaning |
| --- | --- | --- |
| `command` | `$SHELL` | program to run: a string split at spaces (no quoting), or a list |
| `term` | `xterm-ghostty` | `$TERM` for the program |
| `scrollback` | `10000` | maximum scrollback lines |
| `copy_on_select` | `true` | copy a mouse selection: `true` to the primary selection, `"clipboard"` to the primary selection and the clipboard, `false` not at all |
| `mouse_hide_while_typing` | `true` | hide the mouse pointer when a key is typed; moving the mouse, a click, the wheel or a focus change shows it again (Ghostty's default is `false`) |
| `font.family` | `"monospace"` | font families, first match first; fontconfig falls back for missing characters |
| `font.wide_family` | none | families tried first for double-width characters (`'guifontwide'` in ng) |
| `font.size` | `11` | size in points |
| `font.linespace` | `0` | extra pixels between rows |
| `colors.foreground` | libghostty's | default text color |
| `colors.background` | libghostty's | default background |
| `colors.cursor` | text color under the cursor | cursor color |
| `colors.cursor_text` | background color of the cell | text color under a block cursor |
| `colors.selection_foreground` | background color of the cell | selected text color |
| `colors.selection_background` | text color of the cell | selected text background |
| `colors.palette` | libghostty's | palette entries from index 0 (16 for the ANSI colors, up to 256) |
| `cursor.style` | `block` | cursor shape at start and after a program resets it (DECSCUSR 0) |
| `link.url` | `true` | underline a URL under the mouse pointer and open it on a click (Alacritty's default URL hint: `https://`, `http://`, `file:`, `mailto:`, `ssh:`, `git://` and a few more) |
| `link.osc8` | `true` | the same for hyperlinks made with OSC 8 (opens the hyperlink's URI, not its text) |
| `link.modifiers` | `""` | modifiers to hold for links: none, as in Alacritty, or names joined by `+` (`ctrl`, `shift`, `alt`, `super`). While a program takes mouse events, Shift is needed too |
| `link.command` | `xdg-open` | opens a link, given as its last argument: a string split at spaces, or a list |
| `cursor.blink` | `false` | `true`: the cursor blinks unless a program asks for a steady one (DECSCUSR); `false`: it never blinks, even when a program asks (Ghostty's default is to blink) |

From a Ghostty configuration:

| Ghostty | dtty |
| --- | --- |
| `command` | `command` |
| `font-family` (repeated) | `font.family = [...]` |
| `font-size` | `font.size` |
| `foreground`, `background` | `colors.foreground`, `colors.background` |
| `palette = N=#rrggbb` | entry N of `colors.palette` |
| `cursor-color`, `cursor-text` | `colors.cursor`, `colors.cursor_text` |
| `cursor-style` | `cursor.style` |
| `cursor-style-blink` | `cursor.blink` |
| `copy-on-select` | `copy_on_select` |
| `mouse-hide-while-typing` | `mouse_hide_while_typing` |
| `link-url`, `link-osc8` | `link.url`, `link.osc8` (Ghostty needs Ctrl: `link.modifiers = "ctrl"`) |
| `selection-foreground`, `selection-background` | `colors.selection_foreground`, `colors.selection_background` |
| `font-feature` | none: dtty does not shape text, so no ligatures are drawn (`-dlig` is already the case) |
| `font-thicken` | none: Ghostty applies it on macOS only |

While a program reads a password (the pty is in canonical mode with
echo off, as `sudo`, `ssh` and `read -s` set it) the cursor is drawn as
a padlock, as in Ghostty and WezTerm. dtty can only see its own pty, so
a password prompt on an ssh server or inside tmux shows the usual
cursor.

Colors are written `#rrggbb` or `#rgb`. Programs can still change the
colors with OSC 4/10/11/12, and OSC 104/110/111/112 resets them to the
values in the file.

## Keys

| Key | Action |
| --- | --- |
| Ctrl+Shift+V, Shift+Insert | paste the clipboard |
| Ctrl+Shift+C | copy the selection to the clipboard ("Copied to clipboard" is shown) |
| Ctrl+Shift+Q | with `-session`: detach (the program goes on); without, sent to the program as any key |
| Left drag | select (copied to the primary selection, see `copy_on_select`) |
| Double / triple click | select a word / a line |
| Ctrl+Alt+left drag | select a rectangle |
| Middle click | paste the primary selection |
| Click on a link | open it with `link.command` (the link is underlined while the pointer is over it) |
| Shift+PageUp / Shift+PageDown, wheel | scroll back |
| Ctrl+Shift+Up / Ctrl+Shift+Down | scroll to the previous / next shell prompt (see [Shell prompts](#shell-prompts-osc-133)); sent to the program on the alternate screen (Vim, less) |

When a program asks for mouse events (Vim with `mouse=a`, tmux, htop),
clicks, drags and the wheel go to it; hold Shift to select text, or to
click a link, anyway.

A click on a link opens it when the button is released, as in
Alacritty: not when the click clears a selection, when it is the second
click of a double click, or when the pointer moved to another cell
(that is a drag, which selects). Only links whose URI starts with a
scheme (`https:`, `file:`...) are opened.
On the alternate screen of a program that did not ask for them (less,
man), the wheel sends up and down arrow keys, three a notch.

Ctrl+S stops the output and Ctrl+Q lets it go on, but not because of
dtty, which sends both to the program as any key: it is the pty, in the
kernel, that stops. `stty -ixon` (in `~/.bashrc`, say) turns this off.
Full-screen programs such as Vim turn it off while they run and get
Ctrl+S themselves.

## On the Linux VT (dtty-kms)

`dtty-kms` is dtty on the text console, for machines without a desktop
or when the desktop is broken. It draws with KMS (kernel mode setting)
into buffers in memory, with the CPU, and reads the keyboard and mouse
with libinput.
It is **experimental**: it has been tested on one machine
(a laptop panel and an external display, under logind), but not yet
on other graphics drivers or with seatd.

Log in on a VT (Ctrl+Alt+F3, say) and run it:

```sh
./dtty-kms
```

logind (systemd) or seatd lends it the display and the input devices
while its VT is in front, through libseat; no root or `video` group is
needed with logind. Ctrl+Alt+F1..F12 switch VTs. When dtty-kms exits,
even if it is killed, logind or seatd gives the VT back to the text
console.

It reads the same `config.toml` as dtty, with these keys in a `[kms]`
table:

```toml
[kms]
output = ""          # connector, as "HDMI-A-1"; "" for the first connected
displays = "one"     # or "each": a terminal of its own on each display
dpi = 0              # 0: from the display's physical size (96 if unknown)
xkb_layout = "us"    # also xkb_rules, xkb_model, xkb_variant, xkb_options
repeat_delay = 600   # ms before a held key repeats
repeat_rate = 25     # repeats per second, 0 for none

[kms.touchpad]       # unset keys keep libinput's defaults
accel = 0.5          # pointer speed, -1 to 1
tap = true           # tap to click
dwt = true           # disable while typing
natural_scroll = false

[kms.mouse]          # mice, trackballs, pointing sticks; unset keys keep libinput's defaults
accel = 0            # pointer speed, -1 to 1
accel_profile = "adaptive"  # or "flat": the same speed however fast it moves
natural_scroll = false
left_handed = false  # swap the left and right buttons

[kms.display."HDMI-A-1"]  # one display, by connector name
dpi = 96             # over kms.dpi for this display only
```

| Key | Default | Meaning |
| --- | --- | --- |
| `kms.output` | first connected | the display to use; other displays are left alone. With `displays = "each"`, the display that has the keyboard focus at start |
| `kms.displays` | `"one"` | `"each"` shows a terminal of its own on each display (see below) |
| `kms.dpi` | from the display | pixel density for `font.size`; `-dpi` overrides it |
| `kms.display."NAME".dpi` | `kms.dpi` | pixel density of one display; a table for a display that is not connected is ignored; `-dpi` overrides it too |
| `kms.xkb_*` | xkbcommon's defaults (`XKB_DEFAULT_LAYOUT` and so on) | keyboard layout, as `setxkbmap` names it |
| `kms.repeat_delay`, `kms.repeat_rate` | `600`, `25` | key repeat, as xkb's defaults |
| `kms.touchpad.*` | libinput's (no tap, speed 0) | touchpad speed, tap to click, disable while typing, natural scrolling; a compositor sets these under a desktop |
| `kms.mouse.*` | libinput's (speed 0, adaptive for most mice) | the same for the other pointer devices, plus the acceleration profile and left-handed buttons |

What differs from the window:

| | dtty | dtty-kms |
| --- | --- | --- |
| Size | window size | the display's mode; if that display is unplugged, dtty-kms moves to one still connected (`kms.output` first), in its mode, with the fonts at its density |
| Clipboard | the desktop's clipboard and primary selection | one register of dtty-kms's own, lost on exit; selections, Ctrl+Shift+C/V, Shift+Insert, the middle click and OSC 52 use it |
| Input method | Fcitx 5, IBus | none (Compose and dead keys work) |
| Title, OSC 7501 status, OSC 9;4 progress, bell, notifications | window title, urgency, notification server | not shown |
| Links | `link.command` (`xdg-open`) | opened only if `link.command` is set in the file |
| Mouse pointer | the desktop's | drawn by dtty-kms: an arrow, an I-beam over text, a blue arrow over a link |
| Options | | `-output`, `-dpi`; no `-geometry` or `-class`; `-session` and `-sessions` as dtty |

### A terminal on each display

With `displays = "each"`, dtty-kms starts a terminal on every connected
display, each with its own program, grid and fonts at that display's
density. One keyboard and one mouse serve them all:

| | |
| --- | --- |
| Keys | go to the display with the keyboard focus, at first `kms.output` or the built-in panel |
| Ctrl+Shift+Right, Ctrl+Shift+Left | move the focus to the next or previous display; programs do not see these keys |
| Mouse | the displays are side by side, the built-in panel on the left, others to its right in connector order; the pointer moves across them. A click on a display without the focus moves the focus there and goes no further. The wheel scrolls the display under the pointer |
| Focus | the displays without it draw a hollow cursor; programs that ask for focus events (Neovim) get them |
| A program exits | its display shows the text console again; dtty-kms exits with the last one |
| A display is unplugged | its program goes on unseen and comes back on that connector when a display is plugged in again; a display on another connector gets a new terminal |
| Clipboard | one register for every display |
| `-session NAME` | only the display focused at start attaches to the session; the others start `command` |
| Ctrl+Alt+F1..F12 | switch every display to the other VT at once (a VT belongs to the whole seat) |

Displays on a second graphics card are not used: dtty-kms takes the
first card that has a connected display.

## Sessions

With `-session NAME`, the program does not run in the window's
process but in a small daemon of its own, which outlives the window:

```sh
dtty -session work          # in ntw: starts the session, or attaches to it
# close the window: the program goes on
dtty-kms -session work      # on a VT, the same program, as it was left
dtty -sessions              # the sessions running
```

- The first `-session NAME` starts the daemon: the same binary, run as
  `-daemon NAME` in a session of its own, with its socket in
  `$XDG_RUNTIME_DIR/dtty/NAME.sock` and its errors in `NAME.log` beside
  it. `-e`, `-config` and `-term` count only then; the program's
  environment is the one of the client that started it.
- Closing a window or pressing Ctrl+Shift+Q detaches (the only way
  for dtty-kms, short of a signal). The daemon ends with its
  program, and so do the clients still attached. To end it from outside,
  send it SIGTERM.
- Any number of clients can attach. The terminal has the size of the
  last one to type, paste or click; the others show it at the top left
  with the rest blank, or cut to their size around the cursor.
- The scrollback position and the selection are shared by all clients.
- What one client copies, the others get too, so dtty-kms can paste what
  was copied on the desktop.
- dtty and dtty-kms must be the same build. Attaching to a session that
  another build started fails with a message: end that program first.
- Without `-session`, dtty runs as before: no daemon, nothing resident.

Measured in the cloud (no GPU, Xvfb, 120x40, 20 MB of colored text by
`cat`, 10 runs each, median): 45.5 MiB/s standalone, 67.2 MiB/s in a
session (the parsing and the drawing are in two processes then). From a
key to the frame that shows its echo, the daemon adds about 0.09 ms
(`go test -bench Echo ./internal/daemon`). Input latency on a desktop
(`scripts/bench/latency.sh`) is not measured yet.

## Images

dtty shows images sent with the
[Kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/)
(for example `kitty +kitten icat picture.png`, `chafa -f kitty`, or
image previews in yazi). libghostty-vt parses and stores them; dtty
decodes PNG with Go's `image/png` and draws them. Sixel and the iTerm2
protocol are not supported.

- Programs can send pixels in the escape sequence, or as a file, a
  temporary file (in the system temporary directories) or a shared
  memory object, as in Ghostty.
- Up to 320 MB of decoded images are kept per screen (Ghostty's
  default).
- The z-index decides where an image goes, as in kitty: z >= 0 above
  the text, z < 0 below the text, z < -1073741824 also below cells that
  have their own background color.
- Animated images play.

## Clipboard from programs (OSC 52)

A program can put text in the clipboard with OSC 52 (Neovim's
`clipboard-osc52` provider, tmux's `set-clipboard`), also over ssh.
dtty takes these writes, as `c` for the clipboard and `p` for the
primary selection, without a toast. Reads (`52;c;?`) are refused: no
program learns what the clipboard holds. In a session, a write goes to
every client.

## Program status (OSC 7501)

Programs can tell dtty what they are doing with the
[program status protocol](https://www.superlogical.com/rex/docs/build/program-status)
(OSC 7501): working (with a percentage), blocked (waiting for the
user), done or error. libghostty-vt parses the reports and answers the
`ESC ] 7501 ; ? ST` query; dtty keeps the records and shows them:

- The window title starts with the most urgent state:
  `[blocked: permission] `, `[error] `, `[done] `, `[working 42%] `.
  Only the state, the kind, the percentage and a count (`×2`) are
  shown, never text from the program.
- When a program becomes blocked, finishes or fails while the window
  is not focused, dtty asks the window manager for attention, as for a
  bell (urgency hint on X11, xdg-activation on Wayland).
- Done and error records go away when the window gets the focus or a
  key is pressed in it. A new shell prompt (OSC 133;A) drops the
  others.

```sh
printf '\e]7501;state=blocked:kind=permission\e\\'; sleep 5
printf '\e]7501;state=clear\e\\'
```

### Progress (OSC 9;4)

Programs that only know ConEmu's older progress bar sequence, OSC 9;4,
show up in the same place:

| Sequence | Title |
| --- | --- |
| `9;4;1;42` (progress) | `[working 42%] ` |
| `9;4;3` (no percentage known) | `[working] ` |
| `9;4;4;42` (paused) | `[paused 42%] ` |
| `9;4;2` (error) | `[error] `, and attention as above |
| `9;4;0` (remove) | nothing |

When a program sends both, OSC 7501 wins, as it says more. Progress goes
away like the records do: an error once seen, the rest at a new shell
prompt (OSC 133;A). A program killed before it removes its progress
leaves it in the title if the shell doesn't mark its prompts.

```sh
for i in $(seq 0 10 100); do printf '\e]9;4;1;%d\e\\' $i; sleep 0.2; done
printf '\e]9;4;0\e\\'
```

## Desktop notifications (OSC 9, OSC 777)

A program can ask for a desktop notification, also over ssh:

```sh
sleep 3; printf '\e]9;done\e\\'                      # a text (iTerm2)
sleep 3; printf '\e]777;notify;build;all green\e\\'  # a title and a text (urxvt)
```

While the window is not focused, dtty sends it to the desktop's
notification server (dunst, mako, GNOME, KDE) over D-Bus and asks the
window manager for attention, as for a bell. Without a server only the
attention is left. In the focused window nothing happens.

- An OSC 9 notification gets the window's title.
- As in Ghostty, at most one notification per second is shown, and the
  same one again only after 5 seconds.
- Clicking a notification does nothing.
- In a session, every client that is not focused shows it. A
  notification sent while no client is attached is lost.
- `9;4` is [progress](#progress-osc-94), not a notification.

## Shell prompts (OSC 133)

Ctrl+Shift+Up and Ctrl+Shift+Down (Ghostty's keys on Linux) put the
previous or next prompt on the first row, so that a long output can be
read from its command. Prompts that are on the last screen are not
scrolled to: that screen is shown as it is.

The shell has to mark its prompts with OSC 133; without marks the keys
do nothing. Unlike Ghostty, dtty does not inject anything into the
shell. With Ghostty installed, source its script, which also works with
themes that rebuild the prompt (the path may differ):

```sh
# ~/.zshrc
source /usr/share/ghostty/shell-integration/zsh/ghostty-integration
# ~/.bashrc
source /usr/share/ghostty/shell-integration/bash/ghostty.bash
```

Without it, for a prompt that is set once, at the end of the file:

```zsh
# ~/.zshrc
PS1=$'%{\e]133;A\a%}'$PS1$'%{\e]133;B\a%}'
_osc133_output() { print -n '\e]133;C\a' }
preexec_functions+=(_osc133_output)
```

```bash
# ~/.bashrc
PS1='\[\e]133;A;redraw=last\a\]'$PS1'\[\e]133;B\a\]'
PS0='\e]133;C\a'
```

## Layout

| Package | Role | From ng |
| --- | --- | --- |
| `cmd/dtty` | command line | new |
| `cmd/dtty-kms` | command line of the VT front end | new |
| `internal/cli` | what both command lines share: config to `ui` options, shell, version | split from `cmd/dtty` |
| `internal/kms` | VT front end: DRM ioctls, output choice, dumb-buffer output, page flips, the platform of `ui` | new |
| `internal/fb` | CPU drawing into XRGB8888: painter, shadow canvas kept between frames, composing into page-flipped buffers | new |
| `internal/xkb` | keyboard for the VT: evdev codes to keys, text, Compose, key repeat (xkbcommon) | new |
| `internal/seat`, `internal/input` | libseat (logind, seatd) and libinput | new |
| `internal/config` | reads `config.toml` (pelletier/go-toml/v2) | new |
| `internal/gui` | SDL3 window, input, input method, clipboard, OpenGL context: the platform of `ui` | ported (`internal/gui`) |
| `internal/ui` | what keys, the mouse and output do; event loop, frame coalescing, timers (blink, password, autoscroll, toast); no SDL | split from `internal/gui` |
| `internal/session` | the program on a pty, the reader and parser goroutines, the terminal and its lock; the terminal of `ui` in standalone use | split from `internal/gui` |
| `internal/pace` | the timing `ui` and `daemon` share: frame coalescing, password watch, animation frames | split from `internal/ui` |
| `internal/daemon` | session daemon: runs a `session` for clients on a Unix socket, frames of changed rows, one frame in flight per client; socket directory, lock and stale sockets | new |
| `internal/wire` | the protocol between the daemon and its clients: framed messages, cells, frames, bitmaps | new |
| `internal/vt` | libghostty-vt terminal; copies its state (images included) into `screen`; encodes keys, pastes, focus | new |
| `internal/link` | finds the link under the pointer: OSC 8 hyperlinks, URLs (Alacritty's regex and trimming) | new |
| `internal/status` | OSC 7501 program status records, OSC 9;4 progress and the title prefix | new |
| `internal/notify` | sends desktop notifications over D-Bus (godbus/dbus/v5), from a goroutine | new |
| `internal/screen` | cells with resolved colors, cursor, dirty rows, images, the underlined link | new (replaces ng's `screen`) |
| `internal/paint` | draws `screen` (rows, images, cursor, preedit) | ported (`internal/paint`) |
| `internal/glview` | draws `screen` with `glr`: grid textures kept between frames, images, cursor, overlays; no window code | split from `internal/gui` |
| `internal/glr` | OpenGL 3.3 drawing of rectangles from textures, one instanced draw per batch; caches the shader program in `~/.cache/dtty` | new (to be ported to ng) |
| `internal/pty` | starts the program on a pty (standard library only) | new |
| `internal/font`, `internal/width`, `internal/atlas` | FreeType/fontconfig glyphs, character widths, glyph atlas | copied (one test format string fixed for Go 1.26 vet) |

## License

MIT, as ng. See [LICENSE](LICENSE).

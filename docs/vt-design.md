# dtty on the Linux VT: design

Status: draft, no code yet. Written 2026-12-17 against `main` at
ad13472. Decided on 2026-12-17: start by hand (3.1), dumb buffers and
CPU drawing for now with room for other outputs later (3.3), a
separate `dtty-kms` binary (3.8), no IME on the VT (3.4), an internal
clipboard register on the VT (3.5). For stage 2: the last client to
type owns the size, viewport and selection are shared, one daemon per
session started on demand (6). Stage 3, a terminal on each display,
is designed (7), with its questions decided on 2026-12-19.

Goal: run dtty on a Linux virtual console (`/dev/ttyN`, no X11 or
Wayland), drawing with KMS, and later let "dtty on ntw" and "dtty on
the VT" show the same session.

- **Stage 0** splits the program and terminal part of `internal/gui`
  from SDL, so that a second front end can use it.
- **Stage 1** adds a KMS front end: dumb buffers, CPU drawing, libseat,
  libinput and xkbcommon. It is useful on its own.
- **Stage 2** (outline only) moves the terminal into a daemon that both
  front ends attach to.

Each statement is marked **[checked]** (read in source or measured),
**[assumed]** (inferred, not checked) or **[open]** (not known yet).

## 1. What dtty has now

```
pty (internal/pty)
  -> feed (reader goroutine + parser goroutine)
  -> vt.Terminal (libghostty-vt; keys -> bytes in vt/input.go)
  -> screen.Screen (cells with resolved colors, cursor, dirty rows;
                    no libghostty, no GUI)
  -> paint (Painter: FillRect / DrawGlyph / DrawImage)
  -> glr (OpenGL 3.3)            paint.ImagePainter (image.RGBA, tests)
```

| Fact | Where | |
| --- | --- | --- |
| `gui.App` owns SDL, GL, the pty, the program, `termMu` and the terminal | `internal/gui/gui.go` | [checked] |
| The reader wakes the main thread with an SDL event (`wake()`) | `gui.go` `readOutput` | [checked] |
| Timers (blink, password poll, autoscroll, animation, toast, refresh) live in `App` and run from the SDL wait timeout | `gui.go` `timers` | [checked] |
| The GL front end paints dirty rows into a screen texture and draws images, cursor, preedit and toast over it at present time | `internal/gui/render.go` | [checked] |
| Selection and the viewport (scroll position) are kept inside libghostty's `Terminal`, one of each | `internal/vt/select.go`, `vt.go` `Scroll` | [checked] |
| `font` uses fontconfig and FreeType only; no GUI dependency | `internal/font` | [checked] |
| Release binaries link libghostty-vt and SDL3 statically; FreeType and fontconfig dynamically | `.github/workflows/release.yml` | [checked] |

## 2. Reference implementations

| Project | What it does | What dtty takes from it |
| --- | --- | --- |
| felis-tty (Rust, about 1,500 lines, ad07b9f) | felis client on a VT: libseat (logind or seatd), libinput + xkbcommon, wgpu offscreen, copied to two XRGB8888 dumb buffers, page flip on vblank, software arrow pointer, `XF86Switch_VT_n` -> `libseat_switch_session` | The seat handling, the modeset-after-enable rule, the VT switch keys. Not the Vulkan renderer: its README says it is "unsuitable for early boot or rescue shells" |
| felis (e7318f6) | Daemon holds the PTY, parser, grid, scrollback and images; clients draw. Row codec per row, "active client owns the size", other clients letterbox; selection is client side | Stage 2 boundary and size policy |
| vtium (Rust, kmscon fork, 32a8516) | Runs as root, replaces getty; does `VT_SETMODE`/`KDSETMODE` itself in "direct mode", or uses libseat in "seat mode" | Its notes on getty replacement; not its own glyph renderer (looked worse than FreeType with Courier 10 Pitch, compared by the author) |
| kmscon | Pango + FreeType on KMS | The current rescue console (tty5); dtty does not replace it |

## 3. Stage 1 decisions

### 3.1 How dtty starts

| Option | Root | Needs | Pros | Cons |
| --- | --- | --- | --- | --- |
| **(a) run by hand after a getty login** (`dtty-kms`, see 3.8) | no | an active logind session on the seat (a getty login is one), or seatd | Nothing to install system-wide; quitting returns to the getty shell; the rescue console stays as it is | One extra command after login |
| (b) systemd unit in place of getty, as the user, with `PAMName=login` | no (unit as root) | a unit per VT, autologin | No getty step | Autologin on a VT; a broken dtty leaves that VT empty |
| (c) run as root and start `/bin/login` (vtium) | yes | | A real getty replacement | A root process that parses fonts and images; most work |

Decided: (a). Starting dtty directly on a VT, (b), comes later; it
needs no change in dtty itself, since it is only a unit file. (c) is
out of scope.

[checked] logind tracks the D-Bus name of the session controller; when
it goes away (exit or crash, `kill -9` included) logind drops the
controller and restores the VT (`session_drop_controller` ->
`session_restore_vt`, systemd `src/login/logind-session.c`). seatd does
the same on client removal (`seat_remove_client` -> `vt_close`). So a
crashed `dtty-kms` gives the text console back.

### 3.2 Seat and VT

- Use **libseat** through cgo (`libseat_open_seat`, `open_device`,
  `close_device`, `dispatch`, `get_fd`, `switch_session`,
  `disable_seat`). It covers logind and seatd. [checked: felis-tty and
  vtium both use it]
- dtty does not call `VT_SETMODE` or `KDSETMODE` itself: logind sets
  `K_OFF`, `KD_GRAPHICS` and `VT_PROCESS` when the controller takes the
  session (`session_prepare_vt`); seatd does the same
  (`terminal_set_keyboard`, `terminal_set_graphics`). [checked]
- Because the keyboard is `K_OFF`, the kernel no longer switches VTs on
  Ctrl+Alt+Fn. dtty maps the keysyms `XF86Switch_VT_1`..`12` (which the
  default xkb keymap puts on Ctrl+Alt+F1..F12) to
  `libseat_switch_session`. [checked: felis-tty `keyboard.rs`]
- **Disable** (VT switched away, suspend): acknowledge with
  `libseat_disable_seat` at once, mark the display inactive, stop
  presenting, suspend libinput (`libinput_suspend`). The terminal keeps
  running and parsing.
- **Enable**: resume libinput, set the CRTC again (another client may
  have changed it; felis-tty's `needs_modeset`), repaint everything.
- DRM master: logind and seatd drop and give back master around
  disable/enable; dtty does not call `DRM_IOCTL_SET_MASTER` itself.
  [assumed: true for logind's `TakeDevice`; check with seatd]
- dtty refuses to start when the seat cannot be taken (for example run
  from inside ntw), with a message that says so, instead of waiting.

### 3.3 Drawing

| | **A. Dumb buffers + CPU** | B. GBM + EGL + glr |
| --- | --- | --- |
| Libraries at run time | none beyond the kernel (DRM ioctls) | Mesa: libgbm, libEGL, a DRI driver |
| Without a GPU (simpledrm, virtio-gpu) | works on any KMS driver | needs Mesa's kms_swrast/llvmpipe through GBM [assumed] |
| Startup | no GL init | eglInitialize was 17 ms of dtty's startup under SDL (2026-12-11 measurement) |
| Rescue use | survives a broken Mesa | breaks with Mesa |
| Code reuse | `paint` as is; a new CPU painter (ImagePainter grown up) | `glr` as is, plus GBM/EGL setup and page flip |
| Speed of a full repaint, 1920x1080 | see below: about 4 ms | GPU, below 1 ms [assumed] |
| Scaling of images | nearest neighbour on the CPU (as ImagePainter) | GPU |

Measured [checked], 1920x1080, grid 213x60 (monospace 11 pt at 96 dpi,
9x18 cells), random printable ASCII in random colors, cloud Xeon at
2.3 GHz, one core:

| Work | Time |
| --- | --- |
| Paint every row with `paint.ImagePainter` (`SetRGBA` per pixel) | 14.7 ms |
| Paint every row with a direct `[]uint32` XRGB8888 painter (about 60 lines) | 4.2 ms |
| Paint one row with the same painter | 0.07 ms |
| Copy a whole 8 MB frame in system memory | 0.74 ms (11 GB/s) |

[open] Writes into a mapped dumb buffer go to write-combined memory on
most drivers and may be slower than the copy above; reading it back is
very slow [assumed], so dtty never reads from it.

Decided: **A** for stage 1, kept replaceable (3.3.1). A typed line repaints one or two rows (well
under 1 ms); a full scroll at 1080p costs about 4 ms of painting plus
the copy, inside the existing frame coalescing. At 4K the full repaint
is about four times as much [assumed], still within one 60 Hz frame.

Design of A:

1. A **shadow canvas** in system memory, XRGB8888 `[]uint32`, the size
   of the mode. It plays the role of the GL screen texture: dirty rows
   (`screen.TakeDirty`) are painted into it, nothing else is.
2. A CPU painter for `paint.Painter` with a **clip rectangle**. A dirty
   row is painted as the GL front end layers a frame, but clipped to the
   row: default background, images below the background, the row's
   backgrounds (`skipDefault`), images below the text, the text, images
   above the text. When `screen.ImageGen` changes, the rows the old and
   new images cover are marked dirty.
3. **Two dumb buffers** with page flip (felis-tty). Each frame copies
   into the back buffer the union of the damage of this frame and the
   previous one (the back buffer is one frame old), then draws the
   overlays on it: cursor, toast, mouse pointer. Overlay rectangles are
   added to the damage of the next two frames, since the shadow does not
   hold them.
4. At most one flip in flight; the DRM page-flip event ends it. Output
   that arrives meanwhile is painted into the shadow and goes out with
   the next flip.
5. `DRM_IOCTL_MODE_DIRTYFB` after each frame for drivers that need it
   (virtio-gpu, udl). [assumed: needed only there; harmless elsewhere]
6. DRM is done with plain ioctls from Go (`syscall`), no libdrm: the
   calls needed are resources, connector, encoder, CRTC, create/map/
   destroy dumb, add/remove FB, set CRTC, page flip, read events. About
   300 lines [assumed]. vtium does its own ioctls too.
7. Output: the first connected connector, its preferred mode (as
   felis-tty). A flag picks a connector by name (`HDMI-A-1`). Other
   outputs are left alone. Hotplug is not handled in stage 1.
8. DPI comes from the connector's physical size (`mmWidth`), so the
   `[font]` size in points means the same physical size as under ntw;
   96 when the size is unknown or absurd. A config key can override it.

#### 3.3.1 Room for other outputs later

Dumb buffers come first, but the KMS front end must not be built
around them. Only one step differs between ways of drawing: turning a
frame into a buffer that KMS can scan out. Seat handling, the choice of
connector and mode, page flips and their events, the main loop, input
and `ui` are the same for all of them.

```
kms front end: seat, connector/mode, CRTC, page flip, loop, input
      |
      | output interface: Resize(w, h), Paint(rows) / Present(damage) -> FB id
      |
      +-- dumbOutput   shadow canvas + CPU painter + 2 dumb buffers  (stage 1)
      +-- gbmOutput    GBM buffer objects + EGL + glr                (later)
```

| Possible output | Uses | When it helps |
| --- | --- | --- |
| Dumb buffers + CPU (stage 1) | kernel only | always works; rescue |
| GBM + EGL + `glr` | Mesa | 4K or more, many images, slow CPU |
| Vulkan (as felis-tty) | Vulkan driver or lavapipe | not planned: heavier than GBM + EGL for the same gain |
| fbdev (`/dev/fb0`) | kernel, no KMS | very old or odd hardware; no page flip or seat handling [assumed] |

To keep GBM + EGL cheap to add:

- The output interface names only what the front end needs (size,
  paint the dirty rows, present with damage, give the framebuffer id
  for the flip), not dumb buffers.
- Stage 0 keeps the GL drawing in `gui/render.go` free of SDL (it is
  already, except `SDL_GL_SwapWindow` and the display scale), so that a
  GBM output can reuse it with an EGL surface instead of an SDL window.
- `-output dumb|gbm` (or a `[kms]` key) chooses the output, with dumb
  buffers as the default and the fallback when GBM or EGL fails.

### 3.4 Input

- **libinput** (cgo, `libinput_udev_create_context` with libseat's
  `open_restricted`/`close_restricted`, as felis-tty's
  `InputInterface`) for keyboards and pointers.
- **xkbcommon** (cgo) for the keymap: text (`xkb_state_key_get_utf8`),
  the unshifted character, modifiers, and Compose (`xkb_compose`).
  Layout from a new `[kms]` table (`xkb_layout`, `xkb_variant`,
  `xkb_options`), else xkbcommon's defaults (`XKB_DEFAULT_*`).
- evdev keycode -> `vt.Key` (W3C physical key) in a table like
  `gui/keys.go`, then `vt.KeyEvent` and the existing `EncodeKey`.
- **Key repeat** is done by dtty: libinput reports no repeats. Delay
  and rate from `[kms]` (defaults 600 ms and 25 Hz, as xkb's). The
  repeat timer joins the other timers.
- **Pointer**: relative motion accumulates into a position clamped to
  the mode; absolute events (VMs, tablets) are scaled. Buttons and axis
  events feed the same selection, mouse reporting and wheel code as the
  GUI. The pointer is drawn by software as an overlay (3.3, step 3): an
  arrow, an I-beam over text, a hand over a link, made of rectangles
  like the padlock cursor. "Hide while typing" works as in the GUI. A
  hardware cursor plane is a later optimisation.
- **IME**: none (decided). There is no Fcitx or IBus without a display server.
  [assumed] Japanese input still works inside Neovim with an in-editor
  input method (skkeleton), which needs no IME.
- Focus is always "focused" while the seat is enabled.

### 3.5 What changes meaning on a VT

| Feature | GUI | VT, stage 1 |
| --- | --- | --- |
| Clipboard | SDL clipboard and primary | dtty's own register: copy-on-select and OSC 52 writes store into it; middle click and Shift+Insert paste from it. Lost on exit (decided; a file or copy/paste commands may come later) |
| Title, OSC 7501 status in the title | window title | not shown |
| Bell, attention | `SDL_FlashWindow` | nothing (no visual effects) |
| Open link | runs `link.command` (xdg-open) | off by default; works if the user sets a command |
| Toast ("Copied") | overlay | same overlay |
| Resize | window size | fixed to the mode |
| Fonts | DPI from SDL | DPI from the connector |

### 3.6 Splitting `gui` (stage 0)

Today `gui.App` mixes three things:

| Part | Fields and functions now | New place |
| --- | --- | --- |
| Program and terminal | `cmd`, `master`, `exited`, `termMu`, `closed`, `outputPending`, `term`, `startProgram`, `readOutput`, `stopProgram`, `checkPassword`, `send` | `internal/session` |
| Front-end logic that is not SDL | key -> `vt.KeyEvent` handling, selection gestures, autoscroll, mouse reporting, wheel, links, blink, toast, password cursor, frame coalescing rules, timers | `internal/ui` |
| SDL and GL | window, events, IME, clipboard, `render.go` | `internal/gui` |

```
            +-----------------+
            | internal/session|  pty, feed, vt.Terminal, termMu,
            |                 |  wake callback, exit, password poll
            +--------+--------+
                     | Session interface (the stage 2 seam)
            +--------+--------+
            |   internal/ui   |  input -> terminal, screen.Screen,
            |                 |  timers, overlays; no SDL, no DRM
            +---+---------+---+
                |         |  Platform interface
        +-------+--+   +--+--------+
        | gui (SDL)|   | kms (DRM) |
        +----------+   +-----------+
```

- `session.Session` replaces the SDL wake event with a `Wake func()`
  given by the front end (an SDL user event; an eventfd for KMS).
- `ui` receives platform-neutral events (key, text, button, motion,
  wheel, focus, resize in pixels) and calls a `Platform` interface for
  what only the front end can do: clipboard get/set, title, attention,
  pointer shape and visibility, open URL, present.
- `ui` talks to the terminal only through a `Session` interface. In
  stages 0 and 1 it is the in-process session; in stage 2 a client
  implements it over a socket. Input crosses it as events
  (`vt.KeyEvent`, mouse events in cells and pixels, paste text), not as
  bytes, because encoding depends on modes that the terminal holds.
- Stage 0 is a refactor with no change in behaviour; the existing tests
  and the bench must give the same results before stage 1 starts.

### 3.7 The KMS main loop

One goroutine (locked to its thread, as libinput and libseat are not
thread-safe [assumed]) waits with `poll(2)` on: the libseat fd, the
libinput fd, the DRM fd (page-flip events), an eventfd written by the
session's `Wake`, with the timeout of the next timer. `termMu` is
released while it waits, as `waitEvent` does now. This is the same
shape as the SDL loop, so `ui`'s coalescing rules (now package
`pace`: `Quiet`, `MaxDelay`, `InputEcho`) apply unchanged.

### 3.8 Binary and build

| Option | GUI binary's dependencies | Pros | Cons |
| --- | --- | --- | --- |
| **One more binary `dtty-kms`** (`cmd/dtty-kms`), same packages | unchanged | GUI users need no libseat or libinput; the KMS binary links no SDL or GL (smaller, fewer things to break in rescue) | Two binaries in the release archive |
| `dtty -kms` in the one binary | + libseat, libinput, libudev | One binary | A release binary that does not start where libseat is missing (Ubuntu desktops do not install libseat1 by default [assumed]) |
| One binary, libseat/libinput loaded with `dlopen` | unchanged | One binary, no new link dependency | More cgo code, errors only at run time |

Decided: `dtty-kms`. Both read the same `config.toml`; `[kms]`
holds what only the VT needs.

CI and release: install libseat, libinput and xkbcommon development
packages; build both binaries. libinput, libseat, libudev and
xkbcommon are linked dynamically [assumed: static libinput is not
practical].

### 3.9 Tests

| Without KMS (CI) | On a real VT (by eye) |
| --- | --- |
| CPU painter vs `paint.ImagePainter`: same pixels for the existing paint test screens | Starts from a getty login; text console back on exit and after `kill -9` |
| Incremental painting (dirty rows only, any order of changes) equals painting the whole frame; a property-based test with the existing `pbt` | Ctrl+Alt+Fn away and back: the screen comes back, keys work, no stuck modifier |
| Damage union of two buffers: after any sequence of frames, both buffers equal the shadow + overlays | Suspend and resume |
| evdev -> `vt.Key` table; xkbcommon text with keymaps compiled from RMLVO (us, jp) without devices | Mouse: selection, reporting in Vim, wheel, pointer drawn and hidden while typing |
| Key repeat timer (delay, rate, release stops it, modifiers change mid-repeat) | Kitty images (e.g. `kitten icat`), emoji, CJK, Courier 10 Pitch |
| Pointer: relative motion clamped, absolute scaled | Speed: `cat` of a large file; key echo feels immediate |
| Seat state machine with a fake libseat: disable acknowledged, no present while disabled, modeset and full repaint after enable | A second output plugged in is left alone |
| `ui` with a fake `Platform` and an in-process session (stage 0) | |

[open] A KMS device in CI: `vkms` needs a kernel module, which GitHub
runners may not allow; a QEMU VM with virtio-gpu (felis-tty's demo) is
possible but slow. Not planned for stage 1.

## 4. Stage 2: a daemon shared by clients

### 4.1 Where the boundary goes

| Option | Daemon sends | Client needs | Late attach | Verdict |
| --- | --- | --- | --- | --- |
| **A. screen state** | rows of `screen.Cell` (changed rows only), cursor, images and placements, title, status, bell | fonts, painter; no libghostty | a full snapshot | **recommended**: `screen` was made independent of libghostty for this reason |
| B. pty bytes | the raw output | its own libghostty | needs the terminal's state, which libghostty cannot export [assumed] | no |
| C. pixels | frames | nothing | easy | no: each client has its own fonts and DPI |
| D. no daemon: dtach, abduco, tmux inside dtty | | | dtach replays nothing; tmux re-emulates (Kitty graphics, OSC 7501 lost or changed) [assumed] | possible stopgap; does not meet the goal |

Input goes the other way as events (3.6). The `Session` interface of
stage 0 is the list of messages.

### 4.2 Clients of different sizes

One pty has one size. [checked: felis's survey, `docs/explanation/
architecture/session-lifecycle.md`] Options:

| Policy | Behaviour | Note |
| --- | --- | --- |
| **Active client owns** (latest input) | the size follows the client the user types in; others letterbox | felis, zmx, tmux `latest`; recommended |
| Smallest | everyone shrinks to the smallest client | tmux `smallest`, zellij; penalises the big screen in use |
| Largest / first | others crop or pan | cropping hides the cursor |

The cell size in pixels (for Kitty image placement and pixel mouse
reports) also follows the active client. Others scale images to their
own cells.

### 4.3 Viewport and selection per client?

libghostty keeps one viewport and one selection per terminal
[checked]. Per-client ones mean saving and restoring them around each
client's sync, or keeping the selection client side over its own copy
(felis). Decided: shared at first (tmux's copy mode is shared by
the clients of a pane too); per client later if it gets in the way.

### 4.4 Other points for stage 2

- Socket in `$XDG_RUNTIME_DIR/dtty/` (`0700`). [assumed] logind keeps
  one runtime directory per user while any of their sessions is alive,
  so the ntw session and a VT login see the same one.
- dtty does not stay resident today, by design. Decided: one daemon
  process per session, started on demand by the first client that asks
  for it (`dtty -session NAME` attaches, or starts it if missing), and
  exiting with its program. One crash takes down one session only. The
  list of sessions is the list of sockets. `dtty` without that option
  stays standalone.
- Daemon and clients are the same build; a version mismatch is refused
  rather than negotiated (felis negotiates; dtty does not need to).
- The program's environment comes from whoever started the daemon
  (`WAYLAND_DISPLAY` set or not).
- OSC 52 and clipboard: the GUI client can copy to Wayland; the VT
  client keeps its register.
- [open] Whether logout of the ntw session kills the daemon depends on
  logind's `KillUserProcesses`; a `systemd-run --user` scope may be
  needed.

### 4.5 What `ui` asks of the terminal today

Stage 2 design, written after stage 1 (2026-12-18). Counted in
`internal/ui` at b21e4e1 [checked]: 30 kinds of calls into
`session.Session` and `vt.Terminal`. They fall into four groups, and
the group decides what each becomes across a socket.

| Group | Calls | Across the socket |
| --- | --- | --- |
| Input that changes the program or the terminal | `EncodeKey`+`Send`, `EncodePaste`, `EncodeFocus`, `EncodeMouse`, `EncodeArrows`, `Scroll`, `ScrollToBottom`, `SelectPress/Drag/Release`, `ClearSelection`, `AutoscrollTick`, `StatusSeen`, `Resize` | a command, client -> daemon, no reply. Encoding happens in the daemon, which knows the modes |
| State read after output | `Sync` (cells, cursor, images), `TakeTitle`, `TakeBell`, `TakeAttention`, `PasswordInput`, `Status` | pushed by the daemon, daemon -> client |
| Flags read while handling input | `MouseTracking`, `WheelSendsArrows`, `HasSelection`, `Autoscroll` | pushed with each frame when they change; the client reads its copy. A flag can be one frame old, as with any terminal that runs the program in another process |
| Questions with an answer | `SelectionText` (copy), `LinkAt` (OSC 8 link under the pointer) | a request with an id and an asynchronous reply. Copy and link underlining already tolerate a frame of delay |

Kept in the client, because they depend on the client's fonts, size
or clock: frame coalescing, blink, toast, pointer hiding, link
underlining (`screen.Link` is drawn by the client), the preedit (GUI),
the key repeat (VT), clipboard access. Image animation is the
exception among timers: it runs in the daemon, which owns the images.

**Pixel positions.** Selection and mouse reports take pixel positions
in a `vt.Geometry`. With clients of different cell sizes, the daemon's
terminal has the active client's geometry (4.2). A client sends a cell
and a fraction within the cell (`col + fx`, `row + fy`); the daemon
turns them into its own pixels. Pixel mouse reports (SGR 1016) then
report the active client's pixels, as a program expects.

### 4.6 The seam in the code (stage 2, step 1)

`ui` gets a `Session` interface with the calls above, and two
implementations:

| Implementation | Where | What it does |
| --- | --- | --- |
| `local` (in the code: `session.Session` itself, since step 3) | standalone `dtty`, `dtty-kms` | today's code: `session.Session` + `vt.Terminal`, one lock, no copies |
| `remote` | `-session NAME` | encodes commands to the socket; applies pushed frames to the client's `screen.Screen` |

Step 1 changes no behaviour: only `local` exists, and the bench
(`scripts/bench/run.sh`) and input-latency numbers must not move. This
is the stage 0 item that was postponed.

### 4.7 Frames and flow control

The daemon owns the terminal and one `screen.Screen` copy of it (the
`Sync` it does today). Per client it keeps the rows that changed since
that client's last frame, and the state flags it last sent.

- Output arrives -> the reader feeds the terminal as now -> the daemon
  syncs at most once per frame, with today's coalescing rules
  (`quietMs`, `maxDelay`, `inputEcho`; now shared in package `pace`)
  moved from `ui` into it.
- Each client has **one frame in flight**: the next frame goes when the
  client acknowledges the last one. A slow client (a VT behind ssh,
  a busy GPU) gets fewer frames with more rows, never a growing queue.
  The other clients are not held back.
- A frame holds the changed rows, the cursor, the default colors, the
  flags that changed, title/bell/status if changed, and image changes.

### 4.8 Wire format

Measured on the cloud machine (one core, 2.3 GHz Xeon), encode plus
decode of `screen.Cell` rows, 213 columns [checked]:

| Format | Full screen (60 rows) | One row | Bytes, full screen | Notes |
| --- | --- | --- | --- | --- |
| `encoding/gob` | 2.86 ms | 52 µs | about 205 KB | no code to write; reflection |
| Hand-written, length-prefixed binary | 0.44 ms | 6.7 µs | about 217 KB | about 300 lines with tests [assumed] |
| JSON | not measured | | larger | no reason to pay for it |
| Protocol Buffers | not measured | | | a code generator and a dependency for a protocol with no other implementation |

Chosen (small, reversible: daemon and clients are always the same
build): **hand-written binary**. 2.9 ms per full screen would take a
sixth of a 60 Hz frame on `cat` of a large file; 0.44 ms does not
matter. Messages are `length (u32) + type (u8) + payload`, integers as
varints. A version string is the first message both ways; a mismatch
closes the connection with a message telling the user to restart the
session.

### 4.9 Attaching, images, detaching

- **Attach**: the daemon sends a snapshot: size, every row, cursor,
  colors, flags, title, status, all images. Then frames.
- **Images**: a bitmap is sent once per client, with an id (the
  daemon's image id and generation); placements refer to ids. A client
  drops bitmaps no placement uses (as `glview` does with textures).
  A 1920x1080 RGBA image is 8 MB: sent once, then free.
- **Detach**: closing a client's window, `dtty-kms` exiting, or
  Ctrl+Shift+Q in either detaches it; the program goes on (decision 10).
- **Program exit**: the daemon sends "exited" to every client, which
  exit, and the daemon exits and removes its socket.

### 4.10 Sizes of clients (decision 6, in detail)

- The last client to send a key, paste or mouse press is active. On
  becoming active it sends its size; the daemon resizes the pty and the
  terminal (one `SIGWINCH`).
- Other clients draw the same grid in their own cell size:
  - grid smaller than the client: drawn at the top left, the rest in
    the default background (letterbox);
  - grid larger: the client shows the rows that hold the cursor,
    bottom-aligned as a shell would scroll (crop). The selection and
    mouse still work in grid cells.
- Typing in a client makes it active at once; no key for "take over".

### 4.11 Starting and the socket

- `dtty -session NAME` and `dtty-kms -session NAME` connect to
  `$XDG_RUNTIME_DIR/dtty/NAME.sock`. If there is none, the binary
  starts itself as the daemon: `-daemon NAME` in a new session
  (`setsid`), stdin/stdout/stderr on `/dev/null`, a log in
  `$XDG_RUNTIME_DIR/dtty/NAME.log`; then connects. The daemon code is in
  both binaries, so a VT-only machine needs only `dtty-kms`.
- The daemon never calls SDL, GL, libseat or libinput. Started from
  `dtty`, the binary still needs SDL's shared libraries to load, as it
  does now.
- Two clients racing to start the same session: the daemon binds the
  socket with an exclusive lock file first; the loser connects to the
  winner.
- A stale socket (daemon killed) is removed when connecting to it fails
  with `ECONNREFUSED`.
- `dtty -sessions` lists the sockets that answer.
- The directory is `0700`; the daemon also checks the peer's uid
  (`SO_PEERCRED`) and refuses others.

### 4.12 What changes for the user

| | Standalone (today) | `-session NAME` |
| --- | --- | --- |
| Closing the window | ends the program | detaches (decision 10) |
| Startup | as now | plus about one connect, or one daemon start [assumed: a few ms] |
| Input latency | as now | plus two Unix-socket hops [assumed: tens of µs]; to be measured with `latency.sh` |
| Throughput (`cat`) | as now | plus encoding, about 0.4 ms per full screen |
| Clipboard | per front end | per front end, and the daemon keeps the last copy for the VT (decision 11) |

## 5. Work items

Stage 0 (no change in behaviour):

- [x] Add `internal/session` (pty, feed, terminal, `termMu`, wake callback, exit, password poll)
- [x] Add `internal/ui` with platform-neutral events and the `Platform` interface
- [x] Move key, mouse, selection, link, blink, toast and timer logic from `gui` to `ui`
- [x] Define the `Session` interface that `ui` uses; input as events
  (done in stage 2, step 1: `ui.Terminal`)
- [x] `gui` becomes SDL + GL + IME + clipboard only
- [x] Keep the GL drawing free of SDL, for a later GBM output (`internal/glview`)
- [x] Tests: `ui` with a fake platform; bench numbers unchanged

Stage 1 (done in the code; not yet run on a real VT):

- [x] Output interface of the KMS front end (3.3.1); dumb buffers as its first output (`internal/kms`)
- [x] CPU painter (XRGB8888, clip rectangle); test against ImagePainter (in `internal/fb`, not `paint`)
- [x] Row-clipped layered painting and image damage; property-based test that incremental painting equals a fresh one, and a test against `paint.Frame`
- [x] DRM ioctls in Go: resources, connector, mode, dumb buffers, FB, CRTC, page flip, events, DIRTYFB
- [x] Output choice (first connected, or by name) and DPI from the connector
- [x] Two-buffer present with damage union and overlays (cursor, toast, pointer)
- [x] libseat binding: open, devices, dispatch, enable/disable, switch session
- [x] libinput binding through libseat; keyboard and pointer events
- [x] xkbcommon binding: keymap from `[kms]`, text, unshifted, modifiers, Compose
- [x] evdev -> `vt.Key` table and key repeat timer
- [x] VT switch keys (`XF86Switch_VT_n`)
- [x] Pointer position, software pointer shapes, hide while typing
- [x] Internal clipboard register
- [x] OSC 52 into the register: writes only, in the window and on the VT; reads are refused (decided 2026-12-18). In a session the daemon sends a write to every client
- [x] KMS main loop (`poll` on seat, input, DRM and a wake pipe; timers)
- [x] `cmd/dtty-kms` and the `[kms]` config table
- [x] CI and release: libseat, libinput, xkbcommon; second binary
- [x] README: how to run it from a VT
- [x] Displays plugged in or out (decided 2026-12-18, option B): udev's DRM hotplug events are watched; when the connector in use goes away, or no longer offers its mode, dtty-kms moves to `kms.output` if connected, else the first connected display, with new buffers, a mode set, the grid fitted and the fonts at the new density. A display that comes is not followed. While another VT is in front, the check waits for the VT to come back
- [ ] Checks on a real VT (3.9, right column)

Stage 2 (designed in 4.5 to 4.12; in this order, each step usable on
its own):

- [x] Step 1: `Session` interface in `ui` (named `ui.Terminal`) and the `local` implementation; throughput unchanged (20 MB `cat` under Xvfb, 20 runs each, median 47.7 MiB/s for both); input latency not measured (no change on that path but an interface call)
- [x] Step 2: wire codec (messages of 4.5, 4.8) with round-trip property tests (`internal/wire`: 25 message types; a cell repeats no colors equal to the cell before; 213x60 encode + decode 0.62 ms and 68 KB, one row 10 µs; truncated and corrupted input is refused without a panic)
- [x] Step 3: daemon (`-daemon NAME`): terminal, coalescing, per-client dirty rows, one frame in flight, snapshot, images by id (`internal/daemon`, serving a listener it is given; the flag, the socket and starting on demand are step 4. `local` became `session.Session` itself, which the daemon calls too. The active client's size is already applied (part of step 5). Tests over a Unix socket: attach, input, two clients with one holding its frames, detach, exit, selection and link answers, bitmaps once per client, version mismatch. `cat` of 20 MB to one client that applies every frame: 77 MiB/s, 17 frames, no painting)
- [x] Step 4: `remote` implementation; `-session NAME` in `dtty` and `dtty-kms`; start on demand, lock, stale sockets, `-sessions` (`ui/remote.go`, `daemon/socket.go`, `cli/session.go`. Answers to selection and copy run in the Sync after they arrive; a link is answered from the last answer for the same cell and frame, so the UI's look-up after each frame does not loop. A copy is also sent to the daemon (decision 11), and a copy from another client goes to the platform's clipboard. `-e` and `-config` only matter when the session starts. Checked under Xvfb: start, detach by killing the window, attach again with the old output on screen, `-sessions`, SIGTERM to the daemon ends the clients and removes the socket, a socket left by `kill -9` is replaced, two clients starting one session at once make one daemon. Not run on a VT)
- [x] Step 5: active client and resize; letterbox and crop in other clients (the daemon part came with step 3. A client keeps the grid as sent and shows a view of it at its own size, `ui/view.go`, so the painters are unchanged: rows past the grid and columns right of it in the default background; a taller grid shows the rows ending at the cursor's; a double-width character cut at the right edge is blanked; images are scaled from the grid's cells to the client's (frames now carry the cell size). Pointer positions and links are moved between view and grid rows. Property test: a view updated after any changes of grid, cursor and sizes equals a fresh view. Checked under Xvfb: a 20x5 window on a 60x12 session shows the last four lines and the cursor)
- [x] Step 6: tests: two clients in one test process on fake platforms (`ui/session_test.go`: typing in one shows in both; the size follows the client that typed, the other letterboxes or crops; a mouse selection in one reaches the other's clipboard; a client that quits detaches, clients that attach later see the old output, and the program's exit ends every client after its last output and the daemon; another build is refused). By hand, ntw and a VT on one session: not yet
- [x] Step 7: README; latency and throughput compared with standalone (README "Sessions". Xvfb, 120x40, 20 MB `cat`, 10 runs each, median: standalone 45.5, session 67.2 MiB/s, parsing and drawing being in two processes. Key to the frame with its echo: 0.15 ms through the daemon against 0.06 ms in one process (`BenchmarkEcho`, `BenchmarkEchoLocal`), about 0.09 ms more. Input latency with `latency.sh` on ntw: not measured)

## 6. Open questions

Decided on 2026-12-17:

| # | Question | Decision |
| --- | --- | --- |
| 1 | How dtty starts on a VT | by hand after a getty login (a); starting directly comes later |
| 2 | How to draw | dumb buffers and CPU now; other outputs (GBM + EGL) later through 3.3.1 |
| 3 | Binary | a second binary, `dtty-kms` |
| 4 | IME on the VT | none |
| 5 | Clipboard on the VT | an internal register; a file under `$XDG_RUNTIME_DIR` or copy/paste commands can be added later by changing where it stores |
| 6 | Size with several clients | the last client to type owns it; the others letterbox |
| 7 | Viewport and selection | shared by all clients at first; a per-client viewport if sharing gets in the way |
| 8 | Daemon unit | one process per session, started on demand, exits with its program |

Decided on 2026-12-18 (the recommended options):

| # | Question | Decision |
| --- | --- | --- |
| 9 | Wire format | hand-written binary (4.8) |
| 10 | Closing a client's window with `-session` | detaches; the program goes on, `exit` in the shell ends it. Ctrl+Shift+Q detaches too, in dtty and dtty-kms (which has no window to close) |
| 11 | Clipboard between clients | the daemon also keeps the last copy; the VT pastes from it (copy in ntw, paste on the VT) |
| 12 | Sessions and logout of ntw | follow logind (`KillUserProcesses`); a `systemd-run --user` scope can come later |

## 7. Stage 3: a terminal on each display

Status: implemented 2026-12-19, not yet run on a real VT. Written 2026-12-19 against `main` at
aa8b5c0. Questions 13 to 19 are decided (2026-12-19, 7.9).

Goal: on a machine with several displays (a laptop with a monitor
plugged in), `dtty-kms` shows a separate terminal on each display, for
one person at one keyboard and one mouse. Input goes to one terminal
at a time, and the user moves that focus between displays. This is not
a mirror (the same terminal on every display, left out on 2026-12-18,
option A), and not vtium's stations (several people at one machine,
each with their own keyboard).

### 7.1 What vtium does

vtium (Rust, kmscon fork, 32a8516) calls such a terminal a **head**:
a terminal for one or more displays, with its own grid, font and
consoles. Read in its docs (`docs/home/displays.md`,
`docs/concepts/heads.md`, ADR-1401) [checked]:

| vtium | What it means | Taken for dtty? |
| --- | --- | --- |
| One process drives every display, on one or more cards | Heads cannot be separate processes: one session owns the seat | yes, it is forced (7.2) |
| Rules in `vtium.conf`, first match wins, place each display, keyboard and mouse in a head | needed for several people; for one person every input follows the focus | no: every input follows the focus |
| A "roaming" keyboard types into the active head; Ctrl+Super+Up/Down makes the next or previous lit head active | the one-person case | yes, the idea; the keys are question 14 |
| Each head shows a mark in its top-right corner for a few seconds when the active head moves, filled on the active one | | no, see question 16 |
| A head on several displays sizes its grid for the smallest | mirroring | no (option A of 2026-12-18) |
| `when-display-lost = keep` (default), `hangup`, `hangup 30s` | | the question of 17 |
| Several consoles per head, Ctrl+Super+Left/Right | | no: tabs and splits are not wanted in dtty |
| Ctrl+Alt+Fn switches the VT for every head at once | the VT belongs to the seat | the same, forced (7.6) |

### 7.2 What changes in dtty-kms

Today `kms.Console` is one `ui.Platform` for one `ui.UI`, and
`ui.Run` owns the loop: it waits on the platform, coalesces output and
presents [checked: `internal/ui/ui.go` `Run`, `internal/kms/console.go`].
The seat, libinput, the DRM device and the udev monitor are opened
once. With heads:

```
               kms.Console (one thread: seat, libinput, DRM fd, udev, key repeat)
                 |   routes input to the focused head; flip events by CRTC
       +---------+----------+
       |                    |
   head eDP-1           head HDMI-A-1         one per display
   ui.UI + session      ui.UI + session       (own pty, terminal, grid)
   font set, DPI        font set, DPI
   dumb output, CRTC    dumb output, CRTC
```

| Part | Today | With heads |
| --- | --- | --- |
| Seat, libinput, xkb state, key repeat, udev | one | one, shared (one keyboard state: modifiers held on one display are held on the next) |
| DRM device | first card that works | the same card; see 7.7 for a second card |
| Target (connector, mode, CRTC) | one | one per head; `chooseCRTC` must not give two heads one CRTC |
| Output (shadow + 2 dumb buffers) | one | one per head. Memory per head: 24 MB at 1080p, 96 MB at 4K (3 frames of 4 bytes a pixel) |
| `ui.UI`, session (pty, program) | one | one per head |
| Fonts | one set at the display's DPI | one set per head at its display's DPI (question 18) |
| Clipboard register | one | one, shared by every head (one person; copy on one display, paste on another) |
| Pointer | one position in the mode | one position, on the focused head or crossing displays (question 13) |

#### 7.2.1 The loop

`ui.Run` blocks in the platform's `Wait` and in its coalescing, so one
thread cannot run two of them as it is.

| | **L1. A goroutine per head** | L2. One thread steps every head |
| --- | --- | --- |
| How | The console thread keeps seat, libinput, DRM events and udev, and sends each head its events on a channel; each head runs `ui.Run` with a small platform whose `Wait` reads that channel and the head's wake pipe | `ui.Run` is split into a step and a deadline; the console polls every head's fds and calls the steps |
| Changes in `ui` | none | the loop and the coalescing (`coalesce` waits inside) |
| Two heads busy at once | each paints on its own core | one waits for the other's painting (about 4 ms a full 1080p repaint, 3.3) |
| Risks | DRM ioctls (`PAGE_FLIP`, `DIRTYFB`, `SET_CRTC`) from several threads on one fd [assumed: the kernel locks them; to check]; disabling the seat must stop every head from presenting before it is acknowledged | a long frame on one head delays input on another |
| Flip events | read by the console thread, routed by the `user_data` dtty gives `PAGE_FLIP` (or `crtc_id`, kernel 4.12+, `DRM_CAP_CRTC_IN_VBLANK_EVENT`) [checked: `drm.h`] | the same |

Recommended: **L1**. It leaves the tested loop as it is, and it can be
changed later without touching anything the user sees.

Seat disable with L1: the console thread sets a flag every head reads
before presenting, waits for the flips in flight (or a short time),
then calls `libseat_disable_seat`. Enable: a mode set and a full
repaint on every head, as now for one.

### 7.3 Turning it on

| Option | What starts | Today's single display | Pros | Cons |
| --- | --- | --- | --- | --- |
| **A. `[kms] displays = "one"` (default) or `"each"`** | `"one"`: as today. `"each"`: a head on every connected display | unchanged by default | no surprise for the rescue use; one key | one more key |
| B. always one head per display | every connected display | changes: a plugged monitor gets a shell | nothing to set | a second shell nobody asked for; the hotplug rule of 2026-12-18 (option B) changes for everyone |
| C. a list, `[kms] displays = ["eDP-1", "HDMI-A-1"]` | the listed ones, in order | unchanged by default | picks which displays | names change between machines and docks (DP-5, DP-6...) |

Recommended: A, with C's list accepted later if needed. `-output`
(`kms.output`) keeps its meaning with `"one"`; with `"each"` it names the
display that has the focus at start.

### 7.4 Questions to decide

#### 13. Where the input goes, and the mouse

| Option | Keyboard | Mouse pointer | Pros | Cons | Later change |
| --- | --- | --- | --- | --- | --- |
| A. Focus by key only | the focused head | stays inside the focused display | least code; no layout | the mouse cannot reach another display without the key | easy to grow into B |
| **B. Pointer crosses displays, click focuses** | the focused head | moves across displays laid out left to right; a click on another display moves the focus there | works like a desktop; selection with the mouse on any display | a layout: order of displays (the built-in one first, others to its right, as ntw does [checked: ntw README]) or set by the user | |
| C. Focus follows the pointer | the head under the pointer | as B | no click | a nudge of the mouse moves the typing elsewhere | |
| D. Devices bound to heads (vtium's rules) | per keyboard | per mouse | several people | needs rules; not the one-person case | |

Recommended: **B**. A click on a display that is not focused moves the
focus there and is not passed to the program, as in most desktops;
dragging a selection there starts after that click. Wheel events go to
the head under the pointer without moving the focus [assumed: what
most desktops do].

#### 14. Keys that move the focus

The keys are taken by dtty-kms before the program sees them, as
Ctrl+Alt+Fn and Ctrl+Shift+Q already are.

| Option | Next / previous | Taken from programs | Notes |
| --- | --- | --- | --- |
| **A. Ctrl+Shift+Right / Ctrl+Shift+Left** | Right / Left | Ctrl+Shift+arrows (some shells and editors select by word with them; Neovim has no default use [assumed]) | the same family as Ctrl+Shift+C/V/Q in dtty |
| B. Ctrl+Super+Up / Down | Up / Down (vtium's keys) | Ctrl+Super chords (programs rarely see Super) | the user knows them if they use vtium |
| C. Super+Left / Right | Right / Left | Super chords | ntw binds mod+Left/Right to the next tab [checked: ntw `examples/init`]; same move, other meaning |
| D. Super+o | one key cycles | Super+o | cycles only; enough for two displays |
| E. Configurable (`[kms] focus_next = "..."`) | any | what the user picks | dtty has no key-binding config yet; a parser for key names is new |

Recommended: A, or B if the user prefers keys that never reach a
program. With two displays, next and previous do the same thing.

#### 15. A program that exits on one display

| Option | What happens | Pros | Cons |
| --- | --- | --- | --- |
| **A. Close the head, show the text console** | that display goes back to what it showed before dtty-kms; dtty-kms exits with the last head | like closing a window | a display shows the text console while dtty-kms still runs |
| B. Close the head, keep it black | that display stays black until dtty-kms exits | no text console behind dtty | a black display with nothing to do |
| C. Start the program again | a new shell on that display | always a shell on each display | `exit` cannot end a display; a command that fails at once loops |
| D. Exit dtty-kms | every head ends when any program exits | simplest | ending one shell ends the others |

Recommended: A. The focus moves to the next head if the closed one had
it.

#### 16. Which display has the focus, on screen

| Option | How | Pros | Cons |
| --- | --- | --- | --- |
| **A. The unfocused heads draw a hollow cursor** | `ui.Focus(false)`, as an unfocused window in ntw [checked: `ui.Focus`, glview hollow cursor] | already there; programs get focus in/out (DECSET 1004), so Neovim's FocusGained works | a hidden cursor (a program that hides it) shows nothing |
| B. A plus a toast with the display's name on each move | the existing toast overlay | clear after the move | a toast is a visual effect; the user dislikes them |
| C. A plus a mark in a corner (vtium) | new overlay | always visible | covers a cell; new drawing |

Recommended: A.

#### 17. A display that is unplugged, or plugged in

With `displays = "one"` the rule of 2026-12-18 (option B, move to
another display) stays. With `"each"`:

| Option | Unplugged | Plugged in | Pros | Cons |
| --- | --- | --- | --- | --- |
| **A. Keep and wait** | the head keeps running unseen; it takes no input (the focus moves on) | a head waiting for that connector name comes back; otherwise a new head starts | nothing is lost when a cable slips or a dock is detached | a running program nobody sees, until the display returns |
| B. End it | the head's program gets SIGHUP | a new head starts | nothing unseen runs | a slipped cable ends a Neovim with unsaved work |
| C. Keep for a time, then end (vtium's `hangup 30s`) | as A, SIGHUP after the time | as A | a middle way | one more setting |
| D. Move it onto a display left | the head replaces or stacks on another display | as A | nothing unseen | two heads on one display need a way to switch between them, which is the tab feature left out |

Recommended: A. A waiting head comes back only on the same connector
name, so another monitor in another dock starts fresh [assumed: names
such as DP-5 can change between docks]. `-session` (stage 2) keeps
programs across any of this, for work that matters.

#### 18. Pixel density and fonts per display

| Option | How | Pros | Cons |
| --- | --- | --- | --- |
| **A. Each head computes its DPI from its connector; `[kms] dpi` overrides all heads** | as today, per head | a point is the same physical size on every display | one override for displays of different density |
| B. A per display: `[kms.display.HDMI-A-1] dpi = ..., font_size = ...` | new table | each display set by hand | names change between docks; more config |
| C. One DPI for every head (the focused display's at start) | | same cell size in pixels everywhere | text is smaller or larger on a display of other density |

Decided (2026-12-19): **A with B's override per display.** Each head
computes its DPI from its connector; a display can be given its own:

```toml
[kms]
dpi = 120            # every display (optional)

[kms.display."HDMI-A-1"]
dpi = 96             # this display only
```

The order is: `[kms.display."NAME"] dpi`, then `[kms] dpi`, then the
connector's physical size, then 96. A table for a connector that is
not connected is ignored, without an error. The table is keyed by
connector name only for now; the same table can later take other keys
(a font size, `command` of question 19 C) and other ways to name a
display (the monitor's EDID name) without changing this one. With
`displays = "one"` the same order applies to the one display, so the
override works before heads exist. `-dpi` on the command line is for
every display and wins over both keys.

#### 19. Where each head's program comes from

| Option | How | Pros | Cons |
| --- | --- | --- | --- |
| **A. `command` everywhere, `-session` on the first** | every head runs `command` (or `-e`) on its own pty; `-session NAME` attaches the head focused at start, the others start `command` | simple; `-session` still means one session | only one head can be a session |
| B. `-session` on every head | every head attaches the same session; the daemon letterboxes it | one setting | that is a mirror, left out on 2026-12-18 |
| C. Per display | `[kms.display.NAME] command` or `session` | a fixed setup (Neovim on one, a shell on the other) | more config; names change between docks |

Recommended: A. Not urgent: it matters only with `-session`.

### 7.5 What stays the same

- `ui`, `session`, the daemon and the wire format: no change (with L1).
- The GUI `dtty`: no change.
- `displays = "one"` behaves as v0.6.x, including hotplug option B.

### 7.6 The VT and the seat

The seat is one, so Ctrl+Alt+Fn switches every head away at once, and
every head comes back together [checked: libseat enables and disables
the whole seat]. A head cannot stay on screen while another VT is
shown. This is not a choice.

### 7.7 Not covered

- A second graphics card (card0 and card1, as some laptops with two
  GPUs wire HDMI to the discrete one [assumed]). dtty-kms opens the
  first card that works [checked: `openDisplay`]. Displays on another
  card would need a second `Device` from libseat and its own flip
  events; the head structure allows it, but it is left for later.
- Several people at once (vtium's stations, closed policy).
- Spanning one terminal over two displays (vtium ADR-1404).

### 7.8 Work items

- [x] Pixel density per display, `[kms.display."NAME"] dpi` (18), for the
  one display of today too
- [x] `ChooseAll` and `Layout`: a target on each connected display, no
  CRTC twice, the built-in panel first; tests with fake resources
- [x] Flip events carry their CRTC in `user_data`; `Events` returns them
- [x] `internal/kms/head.go`: a head is a `ui.Platform` with its own target,
  output, fonts and UI, running `ui.Run` in a goroutine (L1); the console
  thread keeps seat, libinput, DRM events, udev and key repeat, and
  sends each head its events on a channel. With `displays = "one"` there
  is one head, as before
- [x] Seat disable: every head acknowledges (or 500 ms pass) before
  `libseat_disable_seat`
- [x] Focus (13, 14, 16): Ctrl+Shift+Left/Right, a click on another
  display (taken with its release), the wheel to the display under the
  pointer, a press grabs the pointer to its head until the release,
  `ui.Focus` (hollow cursor, focus events)
- [x] Program exit (15): the head restores its CRTC and ends; the focus
  moves on; dtty-kms exits with the last head
- [x] Hotplug (17): a head whose display goes waits unseen and comes
  back on its connector; a new connector gets a new head
- [x] `[kms] displays`; README "A terminal on each display"
- [x] Tests (`console_test.go`, `hotplug_test.go`): keys to the focused
  head only, the focus keys and their releases, the pointer across two
  displays, a click that moves the focus, a drag held on its display,
  the wheel, unplug and plug back, a new connector, a head whose program
  exits, flips routed by CRTC, seat disable waits for the head
- [ ] On a real VT: a laptop with a monitor (test plan)

Not measured: the extra hop of input from the console thread to a
head's goroutine (a channel send and a goroutine wake [assumed: a few
microseconds]).

### 7.9 Decisions

Decided on 2026-12-19 (18 as in 7.4; the others the recommended
options):

| # | Question | Decision |
| --- | --- | --- |
| - | Turning it on (7.3) | `[kms] displays = "one"` (default, as today) or `"each"` |
| - | The loop (7.2.1) | L1, a goroutine per head running `ui.Run` |
| 13 | Input and the mouse | B: the pointer crosses displays laid out left to right (built-in first); a click on another display moves the focus and is not passed to the program; the wheel goes to the head under the pointer |
| 14 | Keys that move the focus | A: Ctrl+Shift+Right and Ctrl+Shift+Left |
| 15 | A program that exits | A: its head closes and its display shows what it showed before; dtty-kms exits with the last head; the focus moves to the next head |
| 16 | Showing the focus | A: a hollow cursor on the other heads (and focus in/out to programs); no toast, no mark |
| 17 | Unplugged, plugged in | A: an unplugged head runs on unseen and takes no input; it comes back on a display with the same connector name; another display starts a new head |
| 18 | DPI per display | automatic per head, overridden by `[kms.display."NAME"] dpi`, then `[kms] dpi` (7.4) |
| 19 | Programs of the heads | A: `command` (or `-e`) on every head; `-session NAME` attaches only the head focused at start |

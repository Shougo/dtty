# dtty

**A simple terminal emulator for Linux, written in Go on top of
[libghostty-vt](https://github.com/ghostty-org/ghostty).**

dtty targets both Wayland and X11. It is at an early stage: for now the
program only checks that libghostty-vt is linked correctly.

## Requirements

| Tool | Version | Used for |
| --- | --- | --- |
| [Go](https://go.dev/) | 1.26 or newer | building dtty (required by go-libghostty) |
| [Zig](https://ziglang.org/) | **0.17.x** (built with 0.17.1) | building libghostty-vt once |
| pkg-config | any | finding libghostty-vt from cgo |
| C compiler | any (gcc or clang) | cgo |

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

Expected output:

```
Hello, dtty!
libghostty-vt 1.0.2 (headers 1.0.2)
```

dtty links libghostty-vt statically by default, so the binary depends only
on libc and does not need `PKG_CONFIG_PATH` or `LD_LIBRARY_PATH` at run
time. To link the shared library instead, build with `-tags dynamic` and
set `LD_LIBRARY_PATH="$HOME/.local/libghostty-vt/lib"` when running.

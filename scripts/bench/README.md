# Measuring dtty

Scripts to compare dtty with other terminals (Ghostty, foot, Alacritty,
kitty) on the same machine, with the same input and the same steps.
Results go to `bench-out/` (ignored by git).

| What | Script | Measures |
|---|---|---|
| Throughput and memory | `run.sh` | MiB/s of `cat` of five files inside each terminal; Pss idle and after the runs |
| Input latency | `latency.sh` | key press → terminal's commit → ntw's output commit → on screen (needs ntw, ntwctl, wtype) |
| Where dtty spends its time | `dtty -stats`, `-cpuprofile`, `-memprofile`, `-exectrace` | counts and profiles of one run |
| Startup | `dtty -trace` | steps to the first frame |

## Throughput and memory

    go build -o dtty ./cmd/dtty
    scripts/bench/run.sh                 # dtty ghostty foot alacritty
    scripts/bench/run.sh dtty foot       # only these

dtty is `./dtty` in the repository if it is there, else `dtty` on `$PATH`
(such as `~/go/bin/dtty` from `go install ./cmd/dtty`); `DTTY=path` picks
another. It must be built from this version: the scripts use `-class`
and `-stats`.

Every window gets the app_id `bench.NAME` and asks for 120x40 cells.
Under ntw, run.sh adds the rule `app_id=^bench\. floating` (it stays until
`ntwctl reload`), so that every terminal gets that size instead of filling
the screen: a tiled window's size in cells depends on each terminal's
font, and more cells cost more to draw.

The files are made once in `~/.cache/dtty-bench` by `benchtool gen`
(fixed seed, 32 MiB each):

| File | Stresses |
|---|---|
| ascii | scrolling plain text |
| sgr | color and bold changes every few characters |
| cjk | double-width Japanese text |
| wrap | 8 KiB lines that wrap |
| cursor | full-screen redraws by cursor moves, no scrolling (as a TUI) |

`cat` ends only when the terminal has read nearly all its output (the pty
buffer is small), so its time is the terminal's. Keep the window visible
and do not use the machine while it runs. The terminals keep their own
fonts and scrollback sizes, which change the numbers; results.tsv records
the window size each one really got.

With `DTTY_FLAGS=-stats` (the default) dtty's counts go into the summary:
time spent parsing (`write`), copying cells (`sync`), painting and
presenting, and the number of cgo calls. For a profile:

    DTTY_FLAGS="-stats -cpuprofile /tmp/dtty.pprof" scripts/bench/run.sh dtty
    go tool pprof -top dtty /tmp/dtty.pprof

The CPU profile sees Go only: time in libghostty-vt, SDL and the GPU
driver shows as `runtime.cgocall`. Use `perf record -g ./dtty` for those.

## Input latency (ntw)

    scripts/bench/latency.sh             # dtty ghostty foot alacritty

Each terminal runs `wtype`, which types 100 characters 120 ms apart; the
tty echoes them and the terminal draws them. ntw (`ntwctl latency start
FILE`) records each press. The "on screen" time is the output's present
event (the page flip with DRM), which includes waiting for the display's
refresh, so it is the same for all terminals on average; the client
commit time is the terminal's own part.

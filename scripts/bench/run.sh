#!/bin/bash
# Measures how fast terminals take in output and how much memory they
# use, with the same files and the same steps for each.
#
#   scripts/bench/run.sh [TERMINAL...]
#
# TERMINAL is dtty, ghostty, foot, alacritty, kitty or odango (default: the first
# four; ones that are not installed are skipped). For each terminal, it
# opens a window running inner.sh, which cats every file REPS times and
# records how long each cat took. cat ends only when the terminal has
# read nearly everything (the pty buffer is small), so the time is the
# terminal's. The window should stay in front and visible while it runs.
#
# Settings (environment):
#   DTTY        dtty binary (default: built from this checkout into $OUT)
#   DTTY_FLAGS  extra dtty flags (default -stats; add for example
#               "-cpuprofile $OUT/dtty.cpu.pprof")
#   REPS        runs of each file (default 5)
#   MIB         size of each file in MiB (default 32)
#   COLS, ROWS  window size in cells (default 120x40). Under ntw the
#               windows float so that they get it (FLOAT=0: tiled);
#               results.tsv records the size each one really got.
#   DATA        where the files are made (default ~/.cache/dtty-bench)
#   OUT         where results go (default bench-out/DATE in the repository)
#   FILES       which files (default: ascii sgr cjk wrap cursor)
#
# Results: $OUT/results.tsv, and $OUT/summary.md made from it.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
REPS=${REPS:-5}
MIB=${MIB:-32}
COLS=${COLS:-120}
ROWS=${ROWS:-40}
DATA=${DATA:-${XDG_CACHE_HOME:-$HOME/.cache}/dtty-bench}
OUT=${OUT:-$repo/bench-out/$(date +%Y%m%d-%H%M%S)}
FILES=${FILES:-ascii sgr cjk wrap cursor}
DTTY_FLAGS=${DTTY_FLAGS:--stats}
# dtty is built from this checkout, so that it is never an old binary.
if [ -z "${DTTY:-}" ]; then
	mkdir -p "$OUT"
	echo "building dtty into $OUT/dtty"
	(cd "$repo" && go build -o "$OUT/dtty" ./cmd/dtty)
	DTTY=$OUT/dtty
fi
terms=("$@")
[ ${#terms[@]} -gt 0 ] || terms=(dtty ghostty foot alacritty)

mkdir -p "$OUT"
export OUT

# The files, made once per size and kept.
if [ ! -e "$DATA/.mib-$MIB" ]; then
	rm -f "$DATA"/.mib-*
	(cd "$repo" && go run ./scripts/bench/benchtool gen -dir "$DATA" -mib "$MIB")
	touch "$DATA/.mib-$MIB"
fi
paths=()
for f in $FILES; do paths+=("$DATA/$f.txt"); done
cat "${paths[@]}" >/dev/null # into the page cache

# shellcheck source=terminals.sh
. "$here/terminals.sh"

# terminal_pid SHELL_PID: the terminal that runs inner.sh, found by going
# up from the shell past any shells or login between them.
terminal_pid() {
	local pid=$1 comm
	while :; do
		pid=$(awk '{print $4}' "/proc/$pid/stat")
		comm=$(cat "/proc/$pid/comm")
		case $comm in
		sh | bash | dash | zsh | fish | login) ;;
		*)
			echo "$pid"
			return
			;;
		esac
	done
}

pss() { awk '/^Pss:/ {print $2}' "/proc/$1/smaps_rollup"; }

# wait_file FILE SECONDS [PID]: waits for FILE; gives up after SECONDS,
# or as soon as PID has exited.
wait_file() {
	local i=0
	while [ ! -e "$1" ]; do
		if [ -n "${3:-}" ] && ! kill -0 "$3" 2>/dev/null; then
			return 1
		fi
		sleep 0.1
		i=$((i + 1))
		[ $i -lt $(($2 * 10)) ] || return 1
	done
}

float_windows
echo "results: $OUT"
for name in "${terms[@]}"; do
	if [ "$name" = dtty ]; then
		if ! check_dtty; then
			echo "== dtty: skipped"
			continue
		fi
		echo "== dtty: $(command -v "$DTTY")"
	elif ! command -v "$name" >/dev/null; then
		echo "== $name: not installed, skipped"
		continue
	fi
	[ "$name" = dtty ] || echo "== $name"
	sync=$(mktemp -d)
	launch "$name" sh "$here/inner.sh" "$sync" "$OUT/results.tsv" "$name" "$REPS" "${paths[@]}"
	launcher=$!
	if ! wait_file "$sync/ready" 30 "$launcher"; then
		if kill -0 "$launcher" 2>/dev/null; then
			echo "   did not start in 30 s, skipped"
			kill "$launcher" 2>/dev/null || true
		else
			echo "   exited before it started, skipped; the end of $OUT/$name.stderr:"
			tail -n 5 "$OUT/$name.stderr" 2>/dev/null | sed 's/^/   | /'
		fi
		continue
	fi
	pid=$(terminal_pid "$(cat "$sync/shell.pid")")
	sleep 1 # let it settle after the first frames
	printf 'pss\t%s\tidle\t%s\n' "$name" "$(pss "$pid")" >>"$OUT/results.tsv"
	echo "   pid $pid ($(cat "/proc/$pid/comm")), running"
	touch "$sync/go"
	wait_file "$sync/done" 3600
	printf 'pss\t%s\tloaded\t%s\n' "$name" "$(pss "$pid")" >>"$OUT/results.tsv"
	touch "$sync/quit"
	wait "$launcher" || true
	rm -rf "$sync"
	sleep 1
done

(cd "$repo" && go run ./scripts/bench/benchtool summary "$OUT") | tee "$OUT/summary.md"

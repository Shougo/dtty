#!/bin/bash
# Measures input latency in each terminal under ntw: wtype types KEYS
# characters, DELAY ms apart, into a window running only wtype, so that
# the tty echoes each one and the terminal draws it. ntw records, for
# each key press, when the terminal committed its new frame, when ntw
# committed the output, and when the output presented it
# ("ntwctl latency start", see ntw's compositor/latency.go).
#
#   scripts/bench/latency.sh [TERMINAL...]
#
# Needs ntw (with the latency command), ntwctl and wtype. Do not touch
# the keyboard or mouse while it runs: the keys go to the focused window.
# A blinking cursor can be taken for the answer to a key; turn blinking
# off in every terminal for clean numbers.
#
# Settings (environment): DTTY, DTTY_FLAGS (default none), COLS, ROWS,
# OUT as in run.sh; KEYS (default 100), DELAY (default 120).
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
COLS=${COLS:-120}
ROWS=${ROWS:-40}
KEYS=${KEYS:-100}
DELAY=${DELAY:-120}
OUT=${OUT:-$repo/bench-out/latency-$(date +%Y%m%d-%H%M%S)}
DTTY_FLAGS=${DTTY_FLAGS:-}
if [ -z "${DTTY:-}" ]; then
	mkdir -p "$OUT"
	(cd "$repo" && go build -o "$OUT/dtty" ./cmd/dtty)
	DTTY=$OUT/dtty
fi
terms=("$@")
[ ${#terms[@]} -gt 0 ] || terms=(dtty ghostty foot alacritty)
for c in wtype ntwctl; do
	command -v $c >/dev/null || {
		echo "$c is not installed" >&2
		exit 1
	}
done
mkdir -p "$OUT"
# shellcheck source=terminals.sh
. "$here/terminals.sh"

text=$(head -c "$KEYS" /dev/zero | tr '\0' 'x')
ntwctl latency start "$OUT/latency.tsv"
trap 'ntwctl latency stop || true' EXIT
float_windows
for name in "${terms[@]}"; do
	if [ "$name" = dtty ]; then
		check_dtty || continue
	elif ! command -v "$name" >/dev/null; then
		echo "== $name: not installed, skipped"
		continue
	fi
	echo "== $name"
	launch "$name" sh -c "sleep 1.5; wtype -d $DELAY -- '$text'; sleep 0.5"
	wait $! || true
	sleep 1
done
trap - EXIT
ntwctl latency stop
(cd "$repo" && go run ./scripts/bench/benchtool latency "$OUT/latency.tsv") | tee "$OUT/latency.md"

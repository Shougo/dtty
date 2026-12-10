# Sourced by run.sh and latency.sh: how to start each terminal with a
# command and a size of COLS x ROWS cells. stderr goes to $OUT/NAME.stderr.
#
# Every window gets the app_id bench.NAME, so that ntw can float it (see
# float_windows) and the latency log can tell the terminals apart.

# launch NAME COMMAND...: starts the terminal NAME running COMMAND.
launch() {
	local name=$1 class=bench.$1
	shift
	case $name in
	dtty)
		# shellcheck disable=SC2086
		"$DTTY" $DTTY_FLAGS -class "$class" -geometry "${COLS}x${ROWS}" -e "$@" 2>>"$OUT/dtty.stderr" &
		;;
	ghostty)
		# No GTK title bar: it takes rows from the size asked for.
		ghostty --gtk-single-instance=false --class="$class" --window-decoration=none --window-width="$COLS" --window-height="$ROWS" -e "$@" 2>>"$OUT/ghostty.stderr" &
		;;
	foot)
		foot --app-id="$class" --window-size-chars="${COLS}x${ROWS}" "$@" 2>>"$OUT/foot.stderr" &
		;;
	alacritty)
		alacritty --class "$class" -o window.dimensions.columns="$COLS" -o window.dimensions.lines="$ROWS" -e "$@" 2>>"$OUT/alacritty.stderr" &
		;;
	kitty)
		kitty --class "$class" -o initial_window_width="${COLS}c" -o initial_window_height="${ROWS}c" "$@" 2>>"$OUT/kitty.stderr" &
		;;
	odango)
		# odango has no flags for the command, the size or the app_id: it
		# runs $SHELL in a 960x600 window with the app_id "odango". So
		# the command goes in a script given as SHELL, and the size in
		# cells depends on its font (results.tsv records it).
		local cmd=$OUT/odango-command.sh
		{
			echo '#!/bin/sh'
			printf 'exec'
			printf ' %q' "$@"
			echo
		} >"$cmd"
		chmod +x "$cmd"
		SHELL=$cmd odango 2>>"$OUT/odango.stderr" &
		;;
	*)
		echo "unknown terminal $name" >&2
		return 1
		;;
	esac
}

# float_windows asks ntw to float the bench.* windows, so that each gets
# the COLS x ROWS it asks for instead of filling the screen (a tiled
# window's size in cells depends on the terminal's font). The rule stays
# until "ntwctl reload"; it matches only these windows. Set FLOAT=0 to
# keep them tiled.
float_windows() {
	[ "${FLOAT:-1}" = 1 ] && command -v ntwctl >/dev/null || return 0
	if ! ntwctl rules | grep -qF 'bench'; then
		ntwctl rule 'app_id=^bench\.' floating
	fi
	# odango's app_id cannot be changed, so all its windows float too.
	if ! ntwctl rules | grep -qF 'odango'; then
		ntwctl rule 'app_id=^odango$' floating
	fi
}

# check_dtty fails when $DTTY is missing or older than the flags these
# scripts use.
check_dtty() {
	if ! command -v "$DTTY" >/dev/null; then
		echo "dtty: $DTTY not found; set DTTY=/path/to/dtty" >&2
		return 1
	fi
	if ! "$DTTY" -help 2>&1 | grep -q -- '-class'; then
		echo "dtty: $(command -v "$DTTY") has no -class flag: it is older than these scripts; rebuild it or set DTTY" >&2
		return 1
	fi
}

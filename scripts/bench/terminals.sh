# Sourced by run.sh and latency.sh: how to start each terminal with a
# command and a size of COLS x ROWS cells. stderr goes to $OUT/NAME.stderr.

# launch NAME COMMAND...: starts the terminal NAME running COMMAND.
launch() {
	local name=$1
	shift
	case $name in
	dtty)
		# shellcheck disable=SC2086
		"$DTTY" $DTTY_FLAGS -geometry "${COLS}x${ROWS}" -e "$@" 2>>"$OUT/dtty.stderr" &
		;;
	ghostty)
		ghostty --gtk-single-instance=false --window-width="$COLS" --window-height="$ROWS" -e "$@" 2>>"$OUT/ghostty.stderr" &
		;;
	foot)
		foot --window-size-chars="${COLS}x${ROWS}" "$@" 2>>"$OUT/foot.stderr" &
		;;
	alacritty)
		alacritty -o window.dimensions.columns="$COLS" -o window.dimensions.lines="$ROWS" -e "$@" 2>>"$OUT/alacritty.stderr" &
		;;
	kitty)
		kitty -o initial_window_width="${COLS}c" -o initial_window_height="${ROWS}c" "$@" 2>>"$OUT/kitty.stderr" &
		;;
	*)
		echo "unknown terminal $name" >&2
		return 1
		;;
	esac
}

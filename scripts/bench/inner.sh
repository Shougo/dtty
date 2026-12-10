#!/bin/sh
# Runs inside the terminal being measured; started by run.sh.
#
#   inner.sh SYNC_DIR RESULTS NAME REPS FILE...
#
# Tells run.sh it is ready (so that it can read the idle memory), waits
# for "go", cats every file REPS times and appends the times to RESULTS,
# then tells run.sh it is done and waits for "quit" (so that run.sh can
# read the memory after the runs while the terminal still has it).
set -u
sync=$1 results=$2 name=$3 reps=$4
shift 4

wait_for() {
	i=0
	while [ ! -e "$1" ]; do
		sleep 0.1
		i=$((i + 1))
		if [ $i -gt 6000 ]; then exit 1; fi
	done
}

echo $$ >"$sync/shell.pid"
touch "$sync/ready"
wait_for "$sync/go"
# The size once the window has settled: a terminal may start the
# program at 80x24 and resize the pty when the compositor answers.
printf 'size\t%s\t%s\n' "$name" "$(stty size)" >>"$results"
for f; do
	base=$(basename "$f" .txt)
	bytes=$(wc -c <"$f")
	r=1
	while [ $r -le "$reps" ]; do
		printf '\033[0m\033[H\033[2J'
		t0=$(date +%s%N)
		cat "$f"
		t1=$(date +%s%N)
		printf 'cat\t%s\t%s\t%s\t%s\n' "$name" "$base" "$bytes" $((t1 - t0)) >>"$results"
		r=$((r + 1))
	done
done
printf '\033[0m\033[H\033[2J%s: done\n' "$name"
touch "$sync/done"
wait_for "$sync/quit"

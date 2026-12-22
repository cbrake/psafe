#!/bin/sh
# Regenerate the README screenshots in screenshots/ from demo.psafe3.
# Needs tmux and python3.
set -eu

cd "$(dirname "$0")/.."
COLS=90
tmp=$(mktemp -d)
trap 'tmux -L psafe-shots kill-server 2>/dev/null || true; rm -rf "$tmp"' EXIT

go build -o "$tmp/psafe" .
mkdir -p screenshots

# shot NAME ROWS KEYS...: start the picker in a ROWS-high terminal, send each
# key (a "-l text" pair types text), wait for the screen to settle, and save it
# as screenshots/NAME.svg.
shot() {
	name=$1
	rows=$2
	shift 2
	t="tmux -L psafe-shots"
	$t kill-server 2>/dev/null || true
	$t new-session -d -s s -x $COLS -y $rows \
		"env TERM=xterm-256color PSAFE_PASSWORD_CMD='echo demo' $tmp/psafe --no-cache demo.psafe3; sleep 60"
	sleep 1
	while [ $# -gt 0 ]; do
		if [ "$1" = -l ]; then
			$t send-keys -t s -l "$2"
			shift 2
		else
			$t send-keys -t s "$1"
			shift
		fi
		sleep 0.2
	done
	sleep 0.5
	$t capture-pane -p -e -t s | python3 scripts/ansi2svg.py $COLS $rows >"screenshots/$name.svg"
	echo "screenshots/$name.svg"
}

shot tree 24 Right Down Down Down Right Down Down Right Down
shot search 24 -l git Down
shot edit 14 -l gitea C-x

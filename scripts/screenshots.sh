#!/bin/sh
# Regenerate the README screenshots in screenshots/ from demo.psafe3.
#
# Each shot runs psafe in a real Ghostty window on Hyprland, drives it through
# tmux, and captures the window with grim. Needs ghostty, tmux, hyprctl, grim
# and python3. A window opens on the current workspace for each shot.
set -eu

cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
t="tmux -L psafe-shots -f /dev/null"
trap '$t kill-server 2>/dev/null || true; rm -rf "$tmp"' EXIT

go build -o "$tmp/psafe" .
mkdir -p screenshots

# client address|geometry prints the screenshot window's address, or its
# position and size for grim, if the window is open.
client() {
	hyprctl clients -j | python3 -c '
import json, sys
for c in json.load(sys.stdin):
    if c["class"] == "psafe.shot":
        x, y = c["at"]
        w, h = c["size"]
        print(c["address"] if sys.argv[1] == "address" else f"{x},{y} {w}x{h}")' "$1"
}

# shot NAME WIDTH HEIGHT KEYS...: open the picker in a window of WIDTH x HEIGHT
# logical pixels, send each key (a "-l text" pair types text), and save the
# window as screenshots/NAME.png.
shot() {
	name=$1 width=$2 height=$3
	shift 3
	$t kill-server 2>/dev/null || true
	$t new-session -d -s s \
		"env PSAFE_PASSWORD_CMD='echo demo' $tmp/psafe --no-cache demo.psafe3; sleep 600"
	$t set -g status off
	setsid ghostty --class=psafe.shot -e tmux -L psafe-shots attach -t s >/dev/null 2>&1 &
	while [ -z "$(client address)" ]; do sleep 0.2; done
	w="address:$(client address)"
	hyprctl dispatch "hl.dsp.window.float({ action = 'enable', window = '$w' })" >/dev/null
	hyprctl dispatch "hl.dsp.window.resize({ x = $width, y = $height, window = '$w' })" >/dev/null
	hyprctl dispatch "hl.dsp.window.center({ window = '$w' })" >/dev/null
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
	grim -g "$(client geometry)" "screenshots/$name.png"
	hyprctl dispatch "hl.dsp.window.close({ window = '$w' })" >/dev/null
	while [ -n "$(client address)" ]; do sleep 0.2; done
	echo "screenshots/$name.png"
}

shot tree 575 340 Right Down Down Down Right Down Down Right Down
shot search 575 340 -l git Down
shot edit 575 215 -l gitea C-x
